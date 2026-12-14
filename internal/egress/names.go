package egress

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// How long the gateway goes by what it was told about a name.
const (
	// nameFreshMin and nameFreshMax bound a record's own TTL: a name with a
	// TTL of a few seconds must not cost a lookup per connection, and one
	// with a TTL of a day must not outlive a site's move.
	nameFreshMin = 30 * time.Second
	nameFreshMax = 5 * time.Minute
	// nameServeStale is how long past that an answer is still handed out at
	// once while it is asked again behind it (RFC 8767), so a page in use
	// never waits for DNS twice. An address that no longer works is found
	// out at the connection, and asked for again there (Forget).
	nameServeStale = time.Hour
	// nameKept is how long an answer stands in when nobody answers any more:
	// a resolver that is down must not take every open site down with it.
	nameKept = 24 * time.Hour
	// staleWait is how long a lookup is given before such an answer is used.
	staleWait = 1500 * time.Millisecond
	// nameMissing is how long "no such name" is believed, and nameFailed a
	// lookup nobody answered: long enough that the verdict and the dial of
	// one request do not both wait for it.
	nameMissing = 10 * time.Second
	nameFailed  = 2 * time.Second
	// namesMax bounds how many names are remembered, and askMax how many one
	// client has the resolvers asked about at once. The next waits for one of
	// those to end, for as long as whoever wants it does: a lookup outlives
	// the connection it was for, and a box that opens and drops them would
	// otherwise leave any number behind.
	namesMax = 8192
	askMax   = 128
	// nameSettled is how old an answer must be to be doubted over one
	// connection that failed.
	nameSettled = 10 * time.Second
	// lookupBudget bounds one whole lookup, every attempt of it: a home
	// router asked for a whole page's names while the line is full can take
	// this long, and a page that is late beats one with holes in it.
	// againBudget is for a name that has just used that up in vain.
	lookupBudget = 14 * time.Second
	againBudget  = 4 * time.Second
	// nameTroubled is how long a failed name counts as one.
	nameTroubled = 2 * time.Minute
	// silentAfter is when a resolver that said nothing to a question, nor to
	// any since, is passed over.
	silentAfter = 4 * time.Second
	// otherFamilyWait is how long the IPv6 answer is waited for once the
	// IPv4 one is in.
	otherFamilyWait = 50 * time.Millisecond
)

// hedges are when a question is asked again, on a new socket and of the next
// resolver, while none has answered; the earlier ones are still listened for.
// DNS is UDP: one lost packet is an ordinary event, and a client that waits
// five seconds before it asks again (as Go's and most do) turns each into a
// page that hangs. A resolver asked a second time is asked the other way, over
// TCP after UDP: one that limits UDP would only drop it again.
var hedges = []time.Duration{0, 600 * time.Millisecond, 1800 * time.Millisecond, 4 * time.Second, 7 * time.Second, 10 * time.Second}

// pauses are how long after a failure (SERVFAIL, REFUSED) the question is asked
// again, once every resolver has had it. Asked at once, one that is overrun
// says the same again, and is the more overrun for it; and one that could not
// find a name out commonly repeats that for ten seconds without looking again,
// so the last question comes after those.
var pauses = []time.Duration{300 * time.Millisecond, 1200 * time.Millisecond, 3 * time.Second, 6 * time.Second}

// Names is what the gateway knows of the names its clients ask for: one
// answer per name, shared by the verdict and the dial, asked for once however
// many requests want it.
type Names struct {
	// ask makes one whole lookup.
	ask func(ctx context.Context, host string) (nameAnswer, error)
	now func() time.Time

	mu      sync.Mutex
	entries map[string]*nameEntry
	askers  map[string]*askerSlots
}

// askerSlots is how many lookups one client has going, and what is closed when
// one ends.
type askerSlots struct {
	going int
	freed chan struct{}
}

type askerKey struct{}

// withAsker says on whose behalf names are looked up under ctx.
func withAsker(ctx context.Context, c *Client) context.Context {
	return context.WithValue(ctx, askerKey{}, clientKey(c))
}

type nameAnswer struct {
	addrs []netip.Addr
	ttl   time.Duration
}

type nameEntry struct {
	// addrs is the last good answer, which ran out at until.
	addrs      []netip.Addr
	got, until time.Time
	// err is what the last lookup ended in when it failed, believed until
	// errUntil.
	err      error
	errUntil time.Time
	// failedAt is when a lookup last came to nothing.
	failedAt time.Time
	// suspect is set when a connection to addrs failed: they are asked for
	// again before they are used.
	suspect bool
	flight  *nameFlight
}

type nameFlight struct {
	who   string
	done  chan struct{}
	addrs []netip.Addr
	err   error
}

func newNames(ask func(ctx context.Context, host string) (nameAnswer, error)) *Names {
	return &Names{ask: ask, now: time.Now, entries: map[string]*nameEntry{}, askers: map[string]*askerSlots{}}
}

// Lookup is the addresses of host, in the order to try them.
func (n *Names) Lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a.Unmap()}, nil
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return nil, notFound(host)
	}
	n.mu.Lock()
	now := n.now()
	e := n.entry(host, now)
	if !e.suspect && e.addrs != nil && now.Before(e.until) {
		defer n.mu.Unlock()
		return e.addrs, nil
	}
	stale := e.addrs
	if stale != nil && now.After(e.until.Add(nameKept)) {
		stale = nil
	}
	if e.err != nil && now.Before(e.errUntil) {
		defer n.mu.Unlock()
		if stale != nil {
			return stale, nil
		}
		return nil, e.err
	}
	f := e.flight
	if f == nil {
		who, _ := ctx.Value(askerKey{}).(string)
		freed, ok := n.begin(who)
		if !ok {
			n.mu.Unlock()
			if stale != nil {
				return stale, nil
			}
			select {
			case <-freed:
				return n.Lookup(ctx, host)
			case <-ctx.Done():
				return nil, gaveUp(ctx, host)
			}
		}
		f = &nameFlight{done: make(chan struct{}), who: who}
		e.flight = f
		budget := lookupBudget
		if !e.failedAt.IsZero() && now.Sub(e.failedAt) < nameTroubled {
			budget = againBudget
		}
		go n.fly(host, f, budget)
	}
	atOnce := stale != nil && !e.suspect && now.Before(e.until.Add(nameServeStale))
	n.mu.Unlock()
	if atOnce {
		return stale, nil
	}
	var patience <-chan time.Time
	if stale != nil {
		t := time.NewTimer(staleWait)
		defer t.Stop()
		patience = t.C
	}
	select {
	case <-f.done:
		if f.err != nil && stale != nil && !isNotFound(f.err) {
			return stale, nil
		}
		return f.addrs, f.err
	case <-patience:
		return stale, nil
	case <-ctx.Done():
		return nil, gaveUp(ctx, host)
	}
}

// gaveUp is the error of a lookup whose caller's time ran out, or who left.
func gaveUp(ctx context.Context, host string) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &net.DNSError{Err: "i/o timeout", Name: host, IsTimeout: true, IsTemporary: true}
	}
	return ctx.Err()
}

// begin takes one of who's lookups, or says what to wait for when all of them
// are going.
func (n *Names) begin(who string) (freed <-chan struct{}, ok bool) {
	a := n.askers[who]
	if a == nil {
		a = &askerSlots{freed: make(chan struct{})}
		n.askers[who] = a
	}
	if a.going >= askMax && who != "" {
		return a.freed, false
	}
	a.going++
	return nil, true
}

func (n *Names) end(who string) {
	a := n.askers[who]
	if a.going--; a.going == 0 {
		delete(n.askers, who)
	}
	close(a.freed)
	a.freed = make(chan struct{})
}

// Forget says the addresses of host did not work: the next lookup asks again,
// unless it was only just asked. Everybody's next lookup waits for that one, so
// a client knocking at a closed port must not have it made each time.
func (n *Names) Forget(host string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if e := n.entries[strings.ToLower(strings.TrimSuffix(host, "."))]; e != nil && n.now().Sub(e.got) >= nameSettled {
		e.suspect = true
	}
}

// entry is host's entry, made when there is none.
func (n *Names) entry(host string, now time.Time) *nameEntry {
	if e := n.entries[host]; e != nil {
		return e
	}
	if len(n.entries) >= namesMax {
		// What has run out goes first; then whatever the map hands over,
		// which is as good as random.
		for h, e := range n.entries {
			if e.flight == nil && now.After(e.until) && now.After(e.errUntil) {
				delete(n.entries, h)
			}
		}
		for h, e := range n.entries {
			if len(n.entries) < namesMax*3/4 {
				break
			}
			if e.flight == nil {
				delete(n.entries, h)
			}
		}
	}
	e := &nameEntry{}
	n.entries[host] = e
	return e
}

// fly makes the lookup for everyone waiting on f. It is nobody's own: a
// caller that gives up does not cut it short for the others, nor for the
// cache.
func (n *Names) fly(host string, f *nameFlight, budget time.Duration) {
	defer close(f.done)
	f.err = &net.DNSError{Err: "the lookup failed", Name: host, IsTemporary: true}
	defer func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.end(f.who)
		e := n.entry(host, n.now())
		e.flight = nil
		now := n.now()
		if f.err == nil {
			return
		}
		e.err, e.errUntil, e.failedAt = f.err, now.Add(nameFailed), now
		if isNotFound(f.err) {
			e.errUntil, e.failedAt = now.Add(nameMissing), time.Time{}
			e.addrs = nil
		}
	}()
	defer survive("a name lookup")
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	a, err := n.ask(ctx, host)
	if err == nil && len(a.addrs) == 0 {
		err = notFound(host)
	}
	f.addrs, f.err = a.addrs, err
	if err != nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	e := n.entry(host, n.now())
	e.addrs, e.err, e.suspect, e.failedAt = a.addrs, nil, false, time.Time{}
	e.got = n.now()
	e.until = e.got.Add(min(max(a.ttl, nameFreshMin), nameFreshMax))
}

func notFound(host string) error {
	return &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func isNotFound(err error) bool {
	var de *net.DNSError
	return errors.As(err, &de) && de.IsNotFound
}

// asker makes the gateway's lookups: the container's hosts file first, then
// the resolvers the control plane named.
type asker struct {
	upstreams *upstreams
	// fallback answers when no resolver is named (the container's own
	// resolv.conf).
	fallback *net.Resolver
	// v6 reports whether the gateway reaches the internet over IPv6 at all,
	// and whether that is the way to prefer.
	v6 func() (usable, preferred bool)
	// search is the container's search list, for names with no dot in them.
	search func() []string
	dial   func(ctx context.Context, network, addr string) (net.Conn, error)
}

// hostsFile reads the container's hosts file and nothing else: Go's resolver
// looks there first, and this one has nowhere to go after it.
var hostsFile = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
	return nil, errors.New("egress: only the hosts file is asked")
}}

func (a *asker) ask(ctx context.Context, host string) (nameAnswer, error) {
	if addrs, err := hostsFile.LookupNetIP(ctx, "ip", host); err == nil && len(addrs) > 0 {
		return nameAnswer{addrs: a.order(unmap(addrs)), ttl: nameFreshMin}, nil
	}
	if len(a.upstreams.order()) == 0 {
		addrs, err := a.fallback.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nameAnswer{}, err
		}
		return nameAnswer{addrs: a.order(unmap(addrs)), ttl: nameFreshMin}, nil
	}
	names := []string{host}
	if !strings.Contains(host, ".") && a.search != nil {
		// A short name is one of the operator's own network: it is tried
		// where they say, and only then as it stands.
		names = nil
		for _, d := range a.search() {
			names = append(names, host+"."+d)
		}
		names = append(names, host)
	}
	var out nameAnswer
	var err error
	for _, name := range names {
		if out, err = a.both(ctx, name); err == nil || !isNotFound(err) {
			break
		}
	}
	if isNotFound(err) {
		err = notFound(host)
	}
	return out, err
}

// both asks for the name's IPv4 and IPv6 addresses at once. The second is
// never waited for long: it is there to be raced, not to hold up the first, and
// it is not asked for again once the first is in.
func (a *asker) both(ctx context.Context, name string) (nameAnswer, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type res struct {
		a   nameAnswer
		err error
	}
	four, six := make(chan res, 1), make(chan res, 1)
	go func() {
		r := res{err: &net.DNSError{Err: "the lookup failed", Name: name, IsTemporary: true}}
		defer func() { four <- r }()
		defer survive("a name lookup")
		r.a, r.err = a.hedged(ctx, name, dnsmessage.TypeA)
	}()
	usable := false
	if a.v6 != nil {
		usable, _ = a.v6()
	}
	if usable {
		go func() {
			r := res{err: &net.DNSError{Err: "the lookup failed", Name: name, IsTemporary: true}}
			defer func() { six <- r }()
			defer survive("a name lookup")
			r.a, r.err = a.hedged(ctx, name, dnsmessage.TypeAAAA)
		}()
	}
	r := <-four
	if !usable {
		return r.a, r.err
	}
	var r6 res
	if r.err == nil && len(r.a.addrs) > 0 {
		t := time.NewTimer(otherFamilyWait)
		defer t.Stop()
		select {
		case r6 = <-six:
		case <-t.C:
		}
	} else {
		r6 = <-six
	}
	if len(r6.a.addrs) == 0 {
		return r.a, r.err
	}
	if len(r.a.addrs) == 0 {
		return r6.a, nil
	}
	return nameAnswer{addrs: a.order(append(r.a.addrs, r6.a.addrs...)), ttl: min(r.a.ttl, r6.a.ttl)}, nil
}

// order puts a name's addresses in the order they are tried: the families in
// turn, beginning with the preferred one (RFC 8305), so one that does not
// work costs a moment and never the connection. An IPv6 address the gateway
// has no way to is left out while there is another.
func (a *asker) order(addrs []netip.Addr) []netip.Addr {
	var four, six []netip.Addr
	for _, ad := range addrs {
		if ad.Is4() {
			four = append(four, ad)
		} else {
			six = append(six, ad)
		}
	}
	if len(four) == 0 || len(six) == 0 {
		return addrs
	}
	usable, preferred := false, false
	if a.v6 != nil {
		usable, preferred = a.v6()
	}
	if !usable {
		return four
	}
	first, second := four, six
	if preferred {
		first, second = six, four
	}
	out := make([]netip.Addr, 0, len(addrs))
	for i := 0; i < max(len(first), len(second)); i++ {
		if i < len(first) {
			out = append(out, first[i])
		}
		if i < len(second) {
			out = append(out, second[i])
		}
	}
	return out
}

func unmap(addrs []netip.Addr) []netip.Addr {
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.Unmap())
	}
	return out
}

// hedged asks one question until somebody answers it: of the resolvers in
// turn, the healthy ones first, the next asked when one fails or takes longer
// than an answer should (hedges). The first answer wins; those still waiting
// are left to find out whether their resolver answers at all, which is how a
// dead one comes to be passed over.
func (a *asker) hedged(ctx context.Context, name string, typ dnsmessage.Type) (nameAnswer, error) {
	list := a.upstreams.order()
	type res struct {
		a   nameAnswer
		err error
	}
	attempts := max(len(hedges), len(list))
	got := make(chan res, attempts)
	begin := time.Now()
	qctx, stop := context.WithDeadline(context.Background(), begin.Add(lookupBudget))
	defer func() {
		// The others have as long as it takes to know a dead resolver.
		time.AfterFunc(time.Until(begin.Add(silentAfter+silentAfter/8)), stop)
	}()
	started, failed := 0, 0
	var next time.Time // when to ask again
	ways := make([]way, len(list))
	start := func() {
		i := started % len(list)
		up := list[i]
		ways[i] = up.way(ways[i])
		w := ways[i]
		started++
		next = begin.Add(hedges[min(started, len(hedges)-1)])
		go func() {
			r := res{err: &net.DNSError{Err: "the lookup failed", Name: name, IsTemporary: true}}
			defer func() { got <- r }()
			defer survive("a name lookup")
			r.a, r.err = a.question(qctx, up, w, name, typ)
		}()
	}
	start()
	var last error
	for {
		var again <-chan time.Time
		t := time.NewTimer(time.Until(next))
		if started < attempts {
			again = t.C
		}
		select {
		case r := <-got:
			t.Stop()
			if r.err == nil || isNotFound(r.err) {
				return r.a, r.err
			}
			last = r.err
			failed++
			switch {
			case failed == attempts, failed > len(pauses) && failed >= len(list):
				return nameAnswer{}, last
			case started < len(list):
				start()
			default:
				if at := time.Now().Add(pauses[min(failed, len(pauses))-1]); at.Before(next) || failed == started {
					next = at
				}
			}
		case <-again:
			start()
		case <-ctx.Done():
			t.Stop()
			if last != nil {
				return nameAnswer{}, last
			}
			return nameAnswer{}, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true, IsTemporary: true}
		}
	}
}

// question asks one resolver one question, the way w, and waits for the answer
// as long as ctx, noting what that says about the resolver.
func (a *asker) question(ctx context.Context, up *upstream, w way, name string, typ dnsmessage.Type) (nameAnswer, error) {
	begin := time.Now()
	silent := time.AfterFunc(silentAfter, func() {
		if !up.okSince(begin) {
			// Nothing at all came back, to this question or to any other
			// asked since: not a lost packet but a resolver that is not
			// there.
			up.fail()
		}
	})
	defer silent.Stop()
	out, tcp, err := a.exchange(ctx, up, w, name, typ)
	up.tally(err != nil && !isNotFound(err))
	if err == nil || isNotFound(err) {
		until, _ := ctx.Deadline()
		up.answered(tcp, w.times > 1, until.Add(-lookupBudget))
	}
	var de *net.DNSError
	if err == nil || isNotFound(err) {
		up.ok()
	} else if errors.As(err, &de) && de.IsTimeout && !up.okSince(begin) {
		up.fail()
	}
	return out, err
}

// errTruncated is an answer that did not fit a datagram: ask over TCP. errCut
// is one with nothing in it at all, which is how a resolver that limits UDP
// says the same.
var (
	errTruncated = errors.New("egress: the DNS answer was cut short")
	errCut       = fmt.Errorf("%w to nothing", errTruncated)
)

// exchange makes one query, and over TCP when the answer does not fit UDP.
// over says which way the answer came in the end.
func (a *asker) exchange(ctx context.Context, up *upstream, w way, name string, typ dnsmessage.Type) (out nameAnswer, over bool, err error) {
	// A question that met silence over the shared connection takes one of
	// its own.
	tcp, alone := w.tcp, w.times > 2
	out, err = a.query(ctx, up, tcp, alone, name, typ, true)
	if errors.Is(err, errTruncated) && !tcp {
		if errors.Is(err, errCut) {
			up.prefer(true, "limits questions over UDP")
		}
		tcp = true
		out, err = a.query(ctx, up, tcp, alone, name, typ, true)
	}
	if errors.Is(err, errNoEDNS) {
		out, err = a.query(ctx, up, tcp, alone, name, typ, false)
	}
	if err == nil {
		return out, tcp, nil
	}
	var de *net.DNSError
	if errors.As(err, &de) {
		return out, tcp, err
	}
	if errors.Is(err, errNoStream) || errors.Is(err, errStreamEnded) {
		up.noTCP()
	}
	return out, tcp, &net.DNSError{Err: plainErr(err), Name: name, IsTimeout: isTimeout(err), IsTemporary: true}
}

// errNoEDNS is a resolver too old to be asked with EDNS.
var errNoEDNS = errors.New("egress: the resolver does not take EDNS")

func (a *asker) query(ctx context.Context, up *upstream, tcp, alone bool, name string, typ dnsmessage.Type, edns bool) (nameAnswer, error) {
	qn, err := dnsmessage.NewName(name + ".")
	if err != nil {
		return nameAnswer{}, notFound(name)
	}
	id := uint16(rand.Uint32())
	q := dnsmessage.Question{Name: qn, Type: typ, Class: dnsmessage.ClassINET}
	m := dnsmessage.Message{Header: dnsmessage.Header{ID: id, RecursionDesired: true}, Questions: []dnsmessage.Question{q}}
	if edns {
		var h dnsmessage.ResourceHeader
		if err := h.SetEDNS0(1232, dnsmessage.RCodeSuccess, false); err != nil {
			return nameAnswer{}, err
		}
		m.Additionals = []dnsmessage.Resource{{Header: h, Body: &dnsmessage.OPTResource{}}}
	}
	wire, err := m.Pack()
	if err != nil {
		return nameAnswer{}, notFound(name)
	}
	dial := a.dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	if tcp {
		b, err := up.stream.ask(ctx, func(ctx context.Context) (net.Conn, error) { return dial(ctx, "tcp", up.addr) }, wire, alone)
		if err != nil {
			return nameAnswer{}, err
		}
		out, mine, err := readAnswer(b, id, q)
		if !mine {
			return nameAnswer{}, errors.New("egress: the DNS server answered another question")
		}
		return out, err
	}
	conn, err := dial(ctx, "udp", up.addr)
	if err != nil {
		return nameAnswer{}, err
	}
	defer conn.Close()
	if d, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(d)
	}
	defer context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })()
	if _, err := conn.Write(wire); err != nil {
		return nameAnswer{}, err
	}
	buf := make([]byte, 4096)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return nameAnswer{}, err
		}
		out, mine, err := readAnswer(buf[:n], id, q)
		if !mine {
			// Not the answer to this question: a late one, or a forged one.
			continue
		}
		return out, err
	}
}

// readAnswer reads a resolver's reply. mine is false for one that does not
// answer this question.
func readAnswer(b []byte, id uint16, q dnsmessage.Question) (out nameAnswer, mine bool, err error) {
	name := strings.TrimSuffix(q.Name.String(), ".")
	var p dnsmessage.Parser
	h, err := p.Start(b)
	if err != nil || !h.Response || h.ID != id {
		return out, false, nil
	}
	asked, err := p.Question()
	if err != nil {
		// A refusal may leave the question out.
		if h.RCode == dnsmessage.RCodeFormatError || h.RCode == dnsmessage.RCodeNotImplemented {
			return out, true, errNoEDNS
		}
		return out, false, nil
	}
	if asked.Type != q.Type || !strings.EqualFold(asked.Name.String(), q.Name.String()) {
		return out, false, nil
	}
	switch h.RCode {
	case dnsmessage.RCodeSuccess:
	case dnsmessage.RCodeNameError:
		return out, true, notFound(name)
	case dnsmessage.RCodeFormatError, dnsmessage.RCodeNotImplemented:
		return out, true, errNoEDNS
	default:
		return out, true, &net.DNSError{Err: "the DNS server answered " + strings.TrimPrefix(h.RCode.String(), "RCode"), Name: name, IsTemporary: true}
	}
	if h.Truncated {
		if b[6] == 0 && b[7] == 0 {
			return out, true, errCut
		}
		return out, true, errTruncated
	}
	if err := p.SkipAllQuestions(); err != nil {
		return out, false, nil
	}
	ttl := uint32(1 << 30)
	for {
		rh, err := p.AnswerHeader()
		if err != nil {
			break
		}
		ttl = min(ttl, rh.TTL)
		switch {
		case rh.Type == dnsmessage.TypeA && q.Type == dnsmessage.TypeA:
			r, err := p.AResource()
			if err != nil {
				return out, true, &net.DNSError{Err: "the DNS server's answer could not be read", Name: name, IsTemporary: true}
			}
			out.addrs = append(out.addrs, netip.AddrFrom4(r.A))
		case rh.Type == dnsmessage.TypeAAAA && q.Type == dnsmessage.TypeAAAA:
			r, err := p.AAAAResource()
			if err != nil {
				return out, true, &net.DNSError{Err: "the DNS server's answer could not be read", Name: name, IsTemporary: true}
			}
			out.addrs = append(out.addrs, netip.AddrFrom16(r.AAAA).Unmap())
		default:
			// A CNAME on the way: the resolver sent where it leads too.
			if err := p.SkipAnswer(); err != nil {
				return out, true, &net.DNSError{Err: "the DNS server's answer could not be read", Name: name, IsTemporary: true}
			}
		}
	}
	out.ttl = time.Duration(ttl) * time.Second
	if len(out.addrs) == 0 {
		return out, true, notFound(name)
	}
	return out, true, nil
}

// v6Routes answers whether the gateway's container has a way out over IPv6,
// asked again every so often (a network comes and goes with its host's).
type v6Routes struct {
	mu                sync.Mutex
	at                time.Time
	usable, preferred bool
}

func (v *v6Routes) get() (usable, preferred bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.at.IsZero() && time.Since(v.at) < 30*time.Second {
		return v.usable, v.preferred
	}
	v.at, v.usable, v.preferred = time.Now(), false, false
	// Connecting a datagram socket sends nothing: it only asks the kernel for
	// a route and the address it would leave from.
	c, err := net.Dial("udp6", "[2001:4860:4860::8888]:53")
	if err != nil {
		return false, false
	}
	defer c.Close()
	a := addrOf(c.LocalAddr())
	v.usable = a.IsValid() && a.IsGlobalUnicast()
	// From a unique local address the way out is translated if it is there
	// at all: usable, and not the one to try first (RFC 6724 says the same).
	v.preferred = v.usable && !a.IsPrivate()
	return v.usable, v.preferred
}

// searchList is the container's search domains, less the engine's own.
func searchList() []string {
	b, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return nil
	}
	return searchDomains(string(b))
}

func searchDomains(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || (f[0] != "search" && f[0] != "domain") {
			continue
		}
		out = nil
		for _, d := range f[1:] {
			d = strings.ToLower(strings.Trim(d, "."))
			if d != "" && d != "dns.podman" && len(out) < 3 {
				out = append(out, d)
			}
		}
	}
	return out
}
