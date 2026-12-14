package egress

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

var labAddr = netip.MustParseAddr("192.0.2.7")

// askedNames is a Names over a lookup of the test's own, its clock the test's.
func askedNames(ask func(host string) (nameAnswer, error)) (*Names, *atomic.Int32, func(time.Duration)) {
	asked := &atomic.Int32{}
	n := newNames(func(_ context.Context, host string) (nameAnswer, error) {
		asked.Add(1)
		return ask(host)
	})
	var mu sync.Mutex
	now := time.Now()
	n.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	return n, asked, func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
}

// waitFor polls until ok, or fails the test.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("never came: " + what)
		}
	}
}

// A page asks for one name a hundred times. It used to be a DNS lookup each,
// for the verdict and again for the dial, and one lost packet among them held
// the page for seconds: the spinner that kept spinning.
func TestANameIsLookedUpOnce(t *testing.T) {
	release := make(chan struct{})
	n, asked, _ := askedNames(func(string) (nameAnswer, error) {
		<-release
		return nameAnswer{addrs: []netip.Addr{labAddr}, ttl: time.Minute}, nil
	})
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if a, err := n.Lookup(context.Background(), "Site.example."); err != nil || len(a) != 1 || a[0] != labAddr {
				t.Errorf("lookup = %v, %v", a, err)
			}
		}()
	}
	waitFor(t, "a lookup", func() bool { return asked.Load() == 1 })
	close(release)
	wg.Wait()
	if _, err := n.Lookup(context.Background(), "site.example"); err != nil {
		t.Fatal(err)
	}
	if asked.Load() != 1 {
		t.Fatalf("asked %d times, want once for everybody", asked.Load())
	}
}

// A caller that gives up takes nobody with it, and its answer is kept.
func TestALookupOutlivesWhoAsked(t *testing.T) {
	release := make(chan struct{})
	n, asked, _ := askedNames(func(string) (nameAnswer, error) {
		<-release
		return nameAnswer{addrs: []netip.Addr{labAddr}, ttl: time.Minute}, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	gone := make(chan error, 1)
	go func() { _, err := n.Lookup(ctx, "site.example"); gone <- err }()
	waitFor(t, "a lookup", func() bool { return asked.Load() == 1 })
	cancel()
	if err := <-gone; !errors.Is(err, context.Canceled) {
		t.Fatalf("the one who left got %v", err)
	}
	close(release)
	if a, err := n.Lookup(context.Background(), "site.example"); err != nil || a[0] != labAddr || asked.Load() != 1 {
		t.Fatalf("after: %v, %v, asked %d times", a, err, asked.Load())
	}
}

// An answer that ran out is used at once while it is asked for again, and
// stands in for as long as nobody answers: a resolver that is down must not
// take the sites in use with it.
func TestAStaleAnswerIsServed(t *testing.T) {
	var fail atomic.Bool
	n, asked, pass := askedNames(func(host string) (nameAnswer, error) {
		if fail.Load() {
			return nameAnswer{}, &net.DNSError{Err: "i/o timeout", Name: host, IsTimeout: true}
		}
		return nameAnswer{addrs: []netip.Addr{labAddr}, ttl: time.Second}, nil
	})
	ctx := context.Background()
	if _, err := n.Lookup(ctx, "site.example"); err != nil {
		t.Fatal(err)
	}
	pass(nameFreshMin - time.Second)
	if _, err := n.Lookup(ctx, "site.example"); err != nil || asked.Load() != 1 {
		t.Fatalf("a TTL of a second cost a lookup: %v, %d", err, asked.Load())
	}
	fail.Store(true)
	pass(2 * time.Second)
	if a, err := n.Lookup(ctx, "site.example"); err != nil || a[0] != labAddr {
		t.Fatalf("just run out: %v, %v", a, err)
	}
	waitFor(t, "the lookup behind it", func() bool { return asked.Load() == 2 })
	pass(nameServeStale + time.Minute)
	if a, err := n.Lookup(ctx, "site.example"); err != nil || a[0] != labAddr {
		t.Fatalf("with no resolver answering: %v, %v", a, err)
	}
	pass(2 * nameKept)
	if _, err := n.Lookup(ctx, "site.example"); err == nil {
		t.Fatal("an answer from hours ago was still used")
	}
	fail.Store(false)
	pass(nameFailed + time.Second)
	if _, err := n.Lookup(ctx, "site.example"); err != nil {
		t.Fatalf("once it answers again: %v", err)
	}
}

// A name that is gone is gone, whatever was known of it, and a name whose
// addresses do not answer is asked for again.
func TestAMissingNameAndAForgottenOne(t *testing.T) {
	var missing atomic.Bool
	second := netip.MustParseAddr("192.0.2.8")
	var answer atomic.Pointer[netip.Addr]
	answer.Store(&labAddr)
	n, asked, pass := askedNames(func(host string) (nameAnswer, error) {
		if missing.Load() {
			return nameAnswer{}, notFound(host)
		}
		return nameAnswer{addrs: []netip.Addr{*answer.Load()}, ttl: time.Minute}, nil
	})
	ctx := context.Background()
	if _, err := n.Lookup(ctx, "site.example"); err != nil {
		t.Fatal(err)
	}
	answer.Store(&second)
	// Only just asked: one client's closed port is no reason to ask for all.
	n.Forget("site.example")
	if a, err := n.Lookup(ctx, "site.example"); err != nil || a[0] != labAddr || asked.Load() != 1 {
		t.Fatalf("an answer just had was doubted: %v, %v, %d lookups", a, err, asked.Load())
	}
	pass(nameSettled)
	n.Forget("site.example")
	if a, err := n.Lookup(ctx, "site.example"); err != nil || a[0] != second {
		t.Fatalf("after its address failed: %v, %v", a, err)
	}
	missing.Store(true)
	pass(nameSettled)
	n.Forget("site.example")
	if _, err := n.Lookup(ctx, "site.example"); !isNotFound(err) {
		t.Fatalf("a name that is gone: %v", err)
	}
	was := asked.Load()
	if _, err := n.Lookup(ctx, "site.example"); !isNotFound(err) || asked.Load() != was {
		t.Fatalf("a missing name was asked for again at once: %v", err)
	}
	missing.Store(false)
	pass(nameMissing + time.Second)
	if a, err := n.Lookup(ctx, "site.example"); err != nil || a[0] != second {
		t.Fatalf("a name that came back: %v, %v", a, err)
	}
}

// nameServer is a DNS server on loopback, UDP and TCP on one port, whose
// answer to each query is the test's (nil: none at all).
func nameServer(t *testing.T, answer func(network string, q dnsmessage.Question) *dnsmessage.Message) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	pc, err := net.ListenPacket("udp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close(); pc.Close() })
	reply := func(network string, b []byte) []byte {
		var p dnsmessage.Parser
		h, err := p.Start(b)
		if err != nil {
			return nil
		}
		q, err := p.Question()
		if err != nil {
			return nil
		}
		m := answer(network, q)
		if m == nil {
			return nil
		}
		m.Header.ID, m.Header.Response, m.Questions = h.ID, true, []dnsmessage.Question{q}
		out, err := m.Pack()
		if err != nil {
			t.Error(err)
		}
		return out
	}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			go func(q []byte) {
				if b := reply("udp", q); b != nil {
					_, _ = pc.WriteTo(b, from)
				}
			}(bytes.Clone(buf[:n]))
		}
	}()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var mu sync.Mutex
				for {
					var l [2]byte
					if _, err := readFull(c, l[:]); err != nil {
						return
					}
					b := make([]byte, int(l[0])<<8|int(l[1]))
					if _, err := readFull(c, b); err != nil {
						return
					}
					go func() {
						if b := reply("tcp", b); b != nil {
							mu.Lock()
							defer mu.Unlock()
							_, _ = c.Write(append([]byte{byte(len(b) >> 8), byte(len(b))}, b...))
						}
					}()
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func aRecords(q dnsmessage.Question, addrs ...netip.Addr) *dnsmessage.Message {
	m := &dnsmessage.Message{}
	for _, a := range addrs {
		h := dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class, TTL: 60}
		switch {
		case a.Is4() && q.Type == dnsmessage.TypeA:
			m.Answers = append(m.Answers, dnsmessage.Resource{Header: h, Body: &dnsmessage.AResource{A: a.As4()}})
		case a.Is6() && q.Type == dnsmessage.TypeAAAA:
			m.Answers = append(m.Answers, dnsmessage.Resource{Header: h, Body: &dnsmessage.AAAAResource{AAAA: a.As16()}})
		}
	}
	return m
}

func askerOf(servers ...string) *asker {
	us := &upstreams{}
	us.set(servers)
	return &asker{upstreams: us, v6: func() (bool, bool) { return true, true }}
}

// A lost packet is an ordinary event: the question is asked again in a
// moment, not after the five seconds resolvers usually give it.
func TestALostQueryIsAskedAgainSoon(t *testing.T) {
	var n atomic.Int32
	srv := nameServer(t, func(_ string, q dnsmessage.Question) *dnsmessage.Message {
		if q.Type == dnsmessage.TypeA && n.Add(1) == 1 {
			return nil
		}
		return aRecords(q, labAddr)
	})
	begin := time.Now()
	a, err := askerOf(srv).ask(context.Background(), "site.example")
	if err != nil || len(a.addrs) != 1 || a.addrs[0] != labAddr {
		t.Fatalf("ask = %+v, %v", a, err)
	}
	if d := time.Since(begin); d > 2*time.Second {
		t.Fatalf("a lost query cost %s", d)
	}
}

// With two resolvers, one that says nothing costs a moment once, and one that
// cannot answer (SERVFAIL) nothing at all.
func TestTheOtherResolverIsAsked(t *testing.T) {
	well := nameServer(t, func(_ string, q dnsmessage.Question) *dnsmessage.Message { return aRecords(q, labAddr) })
	sick := nameServer(t, func(_ string, q dnsmessage.Question) *dnsmessage.Message {
		return &dnsmessage.Message{Header: dnsmessage.Header{RCode: dnsmessage.RCodeServerFailure}}
	})
	begin := time.Now()
	if a, err := askerOf(sick, well).ask(context.Background(), "site.example"); err != nil || a.addrs[0] != labAddr {
		t.Fatalf("ask = %+v, %v", a, err)
	}
	if d := time.Since(begin); d > 400*time.Millisecond {
		t.Fatalf("a resolver that said it could not cost %s", d)
	}
	dead := nameServer(t, func(string, dnsmessage.Question) *dnsmessage.Message { return nil })
	begin = time.Now()
	if a, err := askerOf(dead, well).ask(context.Background(), "site.example"); err != nil || a.addrs[0] != labAddr {
		t.Fatalf("ask = %+v, %v", a, err)
	}
	if d := time.Since(begin); d > 2*time.Second {
		t.Fatalf("a silent resolver cost %s", d)
	}
}

// A router asked for a whole page's names at once, over a line that is full,
// fails some and answers others late. The name is asked for again after a
// moment, not four times in the same one, which got the same failure each time
// and a page with holes in it; and an answer that took its time is still one.
func TestAnOverrunResolverIsGivenTime(t *testing.T) {
	var mu sync.Mutex
	var at []time.Time
	failing := nameServer(t, func(_ string, q dnsmessage.Question) *dnsmessage.Message {
		mu.Lock()
		defer mu.Unlock()
		if at = append(at, time.Now()); len(at) < 4 {
			return &dnsmessage.Message{Header: dnsmessage.Header{RCode: dnsmessage.RCodeServerFailure}}
		}
		return aRecords(q, labAddr)
	})
	ipv4 := func(server string) *asker { a := askerOf(server); a.v6 = nil; return a }
	a, err := ipv4(failing).ask(context.Background(), "busy.example")
	if err != nil || len(a.addrs) != 1 {
		t.Fatalf("%v, %v", a, err)
	}
	mu.Lock()
	defer mu.Unlock()
	for i := 1; i < len(at); i++ {
		if gap := at[i].Sub(at[i-1]); gap < pauses[i-1]*9/10 {
			t.Errorf("asked again after %s, want %s", gap, pauses[i-1])
		}
	}

	var n atomic.Int32
	late := nameServer(t, func(_ string, q dnsmessage.Question) *dnsmessage.Message {
		if n.Add(1) > 1 {
			return nil
		}
		time.Sleep(2 * time.Second)
		return aRecords(q, labAddr)
	})
	if a, err := ipv4(late).ask(context.Background(), "late.example"); err != nil || len(a.addrs) != 1 {
		t.Fatalf("an answer that came late: %v, %v", a, err)
	}
}

// A name that cannot be found out costs its first visitor the whole wait, and
// those after it a short one.
func TestABrokenNameIsNotWaitedForTwice(t *testing.T) {
	var budgets []time.Duration
	n := newNames(func(ctx context.Context, host string) (nameAnswer, error) {
		d, _ := ctx.Deadline()
		budgets = append(budgets, time.Until(d).Round(time.Second))
		return nameAnswer{}, &net.DNSError{Err: "the DNS server answered ServerFailure", Name: host, IsTemporary: true}
	})
	now := time.Now()
	n.now = func() time.Time { return now }
	for range 3 {
		if _, err := n.Lookup(context.Background(), "broken.example"); err == nil {
			t.Fatal("no failure")
		}
		now = now.Add(nameFailed + time.Second)
	}
	now = now.Add(nameTroubled)
	_, _ = n.Lookup(context.Background(), "broken.example")
	if want := []time.Duration{lookupBudget, againBudget, againBudget, lookupBudget}; !slices.Equal(budgets, want) {
		t.Errorf("lookups were given %v, want %v", budgets, want)
	}
}

// What a resolver may answer, read as a client should: cut short (asked again
// over TCP), not knowing EDNS (asked without), no such name, and only one of
// the two address families.
func TestWhatAResolverAnswers(t *testing.T) {
	six := netip.MustParseAddr("2001:db8::7")
	many := make([]netip.Addr, 40)
	for i := range many {
		many[i] = netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)})
	}
	srv := nameServer(t, func(network string, q dnsmessage.Question) *dnsmessage.Message {
		switch q.Name.String() {
		case "long.example.":
			if network == "udp" {
				return &dnsmessage.Message{Header: dnsmessage.Header{Truncated: true}}
			}
			return aRecords(q, many...)
		case "both.example.":
			return aRecords(q, labAddr, six)
		case "six.example.":
			return aRecords(q, six)
		}
		return &dnsmessage.Message{Header: dnsmessage.Header{RCode: dnsmessage.RCodeNameError}}
	})
	as := askerOf(srv)
	ctx := context.Background()
	if a, err := as.ask(ctx, "long.example"); err != nil || len(a.addrs) != len(many) {
		t.Errorf("a long answer: %d addresses, %v", len(a.addrs), err)
	}
	if a, err := as.ask(ctx, "both.example"); err != nil || len(a.addrs) != 2 || a.addrs[0] != six {
		t.Errorf("both families: %v, %v, want the preferred one first", a.addrs, err)
	}
	as.v6 = func() (bool, bool) { return false, false }
	if a, err := as.ask(ctx, "both.example"); err != nil || len(a.addrs) != 1 || a.addrs[0] != labAddr {
		t.Errorf("with no way out over IPv6: %v, %v", a.addrs, err)
	}
	as.v6 = func() (bool, bool) { return true, false }
	if a, err := as.ask(ctx, "six.example"); err != nil || len(a.addrs) != 1 || a.addrs[0] != six {
		t.Errorf("IPv6 alone: %v, %v", a.addrs, err)
	}
	if _, err := as.ask(ctx, "none.example"); !isNotFound(err) {
		t.Errorf("no such name: %v", err)
	}
	old := nameServer(t, func(_ string, q dnsmessage.Question) *dnsmessage.Message { return aRecords(q, labAddr) })
	var plain asker
	plain.upstreams = &upstreams{}
	plain.upstreams.set([]string{old})
	first := true
	plain.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := net.Dial(network, addr)
		if err == nil && first {
			first = false
			return &noEDNS{Conn: c}, nil
		}
		return c, err
	}
	if a, err := plain.ask(ctx, "site.example"); err != nil || a.addrs[0] != labAddr {
		t.Errorf("a resolver without EDNS: %v, %v", a.addrs, err)
	}
}

// noEDNS turns the answer it reads into a FORMERR.
type noEDNS struct{ net.Conn }

func (c *noEDNS) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if n > 3 {
		b[3] = b[3]&0xf0 | byte(dnsmessage.RCodeFormatError)
	}
	return n, err
}

// An IP literal and the container's own hosts file need no resolver.
func TestLiteralAddressesAreNotLookedUp(t *testing.T) {
	n, asked, _ := askedNames(func(host string) (nameAnswer, error) { return nameAnswer{}, notFound(host) })
	if a, err := n.Lookup(context.Background(), "::ffff:192.0.2.7"); err != nil || a[0] != labAddr || asked.Load() != 0 {
		t.Fatalf("a literal: %v, %v", a, err)
	}
	if a, err := askerOf("192.0.2.1:53").ask(context.Background(), "localhost"); err != nil || len(a.addrs) == 0 {
		t.Fatalf("localhost: %+v, %v", a, err)
	}
}

// dialled is a guard over a name with addrs, each connecting as connect says.
func dialled(connect func(ctx context.Context, ip string) error, addrs ...string) (*Guard, func() []string) {
	var mu sync.Mutex
	var tried []string
	g := &Guard{}
	g.Resolve = func(context.Context, string) ([]netip.Addr, error) {
		out := make([]netip.Addr, len(addrs))
		for i, a := range addrs {
			out[i] = netip.MustParseAddr(a)
		}
		return out, nil
	}
	g.connect = func(ctx context.Context, _, addr string) (net.Conn, error) {
		ip, _, _ := net.SplitHostPort(addr)
		mu.Lock()
		tried = append(tried, ip)
		mu.Unlock()
		if err := connect(ctx, ip); err != nil {
			return nil, err
		}
		a, b := net.Pipe()
		b.Close()
		return a, nil
	}
	return g, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(tried) }
}

func hang(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }

// A name with several addresses is reached at one that works: at once past one
// that refuses, in a moment past one that says nothing. It took a minute, or
// failed, while the browser beside it would have raced them.
func TestTheNextAddressIsTried(t *testing.T) {
	for _, tc := range []struct {
		name   string
		first  func(ctx context.Context) error
		within time.Duration
	}{
		{"refused", func(context.Context) error { return syscall.ECONNREFUSED }, 150 * time.Millisecond},
		{"no way there", func(context.Context) error { return syscall.ENETUNREACH }, 150 * time.Millisecond},
		{"silent", hang, time.Second},
	} {
		g, tried := dialled(func(ctx context.Context, ip string) error {
			if ip == "2606:4700:4700::1111" {
				return tc.first(ctx)
			}
			return nil
		}, "2606:4700:4700::1111", "8.8.8.8")
		begin := time.Now()
		c, err := g.Dial(context.Background(), nil, "tcp", "site.example:443")
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		c.Close()
		if d := time.Since(begin); d > tc.within || len(tried()) != 2 {
			t.Errorf("%s: %s over %v", tc.name, d, tried())
		}
	}
}

// One connection is opened to a site that is only slow to answer, since the
// kernel sends a lost packet again by itself: to its one address, and to the
// first of several until the resend has gone unanswered too. One that refused
// is not asked twice, and of several failures the telling one is told.
func TestOneAddressAndWorstFailure(t *testing.T) {
	slow := func(ctx context.Context, _ string) error {
		select {
		case <-time.After(1100 * time.Millisecond):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	for _, addrs := range [][]string{{"8.8.8.8"}, {"8.8.8.8", "8.8.4.4", "1.1.1.1"}} {
		g, tried := dialled(slow, addrs...)
		c, err := g.Dial(context.Background(), nil, "tcp", "site.example:443")
		if err != nil || len(tried()) != 1 {
			t.Fatalf("a lost SYN: %v over %v", err, tried())
		}
		c.Close()
	}

	g, tried := dialled(func(context.Context, string) error { return syscall.ECONNREFUSED }, "8.8.8.8")
	if _, err := g.Dial(context.Background(), nil, "tcp", "site.example:443"); !errors.Is(err, syscall.ECONNREFUSED) || len(tried()) != 1 {
		t.Fatalf("refused: %v over %v", err, tried())
	}
	g, _ = dialled(func(_ context.Context, ip string) error {
		if ip == "8.8.8.8" {
			return syscall.ECONNREFUSED
		}
		return syscall.ENETUNREACH
	}, "8.8.8.8", "2606:4700:4700::1111")
	if _, err := g.Dial(context.Background(), nil, "tcp", "site.example:443"); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatalf("a site that refused reads as %v", err)
	}
}

// When nothing at the remembered addresses answers, the name is asked for
// again: the site may have moved.
func TestASiteThatMovedIsFound(t *testing.T) {
	g, tried := dialled(func(_ context.Context, ip string) error {
		if ip == "8.8.8.8" {
			return syscall.ECONNREFUSED
		}
		return nil
	})
	moved := false
	g.Resolve = func(context.Context, string) ([]netip.Addr, error) {
		if moved {
			return []netip.Addr{netip.MustParseAddr("8.8.4.4")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}
	g.Forget = func(string) { moved = true }
	c, err := g.Dial(context.Background(), nil, "tcp", "site.example:443")
	if err != nil {
		t.Fatalf("%v over %v", err, tried())
	}
	c.Close()
}

// One client has only so many lookups going: a box that opens and drops
// connections to made-up names leaves one behind with each. The next waits, as
// long as whoever wants it does; nobody else waits with it.
func TestOneClientsLookupsAreBounded(t *testing.T) {
	release := make(chan struct{})
	n, asked, _ := askedNames(func(host string) (nameAnswer, error) {
		if strings.HasPrefix(host, "made-up") {
			<-release
		}
		return nameAnswer{addrs: []netip.Addr{labAddr}, ttl: time.Minute}, nil
	})
	s, _ := NewState(testApply(t))
	one := withAsker(context.Background(), s.Client(netip.MustParseAddr("10.213.1.1")))
	other := withAsker(context.Background(), s.Client(netip.MustParseAddr("10.213.3.1")))
	var wg sync.WaitGroup
	for i := range askMax + 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(one, 200*time.Millisecond)
			defer cancel()
			if _, err := n.Lookup(ctx, fmt.Sprintf("made-up-%d.example", i)); !isTimeout(err) {
				t.Errorf("lookup %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
	if got := asked.Load(); got != askMax {
		t.Fatalf("%d lookups, want %d", got, askMax)
	}
	if _, err := n.Lookup(other, "site.example"); err != nil {
		t.Fatalf("another client's lookup: %v", err)
	}
	next := make(chan error, 1)
	go func() { _, err := n.Lookup(one, "site2.example"); next <- err }()
	select {
	case err := <-next:
		t.Fatalf("it did not wait: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-next; err != nil {
		t.Fatalf("the lookup that waited: %v", err)
	}
	waitFor(t, "the end of the lookups", func() bool { n.mu.Lock(); defer n.mu.Unlock(); return len(n.askers) == 0 })
}
