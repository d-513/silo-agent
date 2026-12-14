package egress

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"syscall"
	"time"
)

const (
	// connectTimeout bounds one way to an origin. The kernel sends a lost SYN
	// again after 1, 3, 7 and 15 s, and this hears the answer to the last: a
	// line whose router has run out of room for connections drops them for
	// seconds at a time, and what waits gets through where what gave up early
	// shows a page its error.
	connectTimeout = 18 * time.Second
	// familyStagger is how long one address family is given before the other
	// is tried beside it (RFC 8305), connectStagger how long one address is
	// before the next of its family is: past the kernel's own first resend,
	// so a lost packet opens no second connection. Every connection opened
	// takes a place in the tables of the routers on the way, and a page opens
	// hundreds.
	familyStagger  = 250 * time.Millisecond
	connectStagger = 1500 * time.Millisecond
	// connectTries is how many addresses of a name are tried.
	connectTries = 4
	// peerTimeout is how long an origin may leave what it was sent
	// unacknowledged before the connection is given up (hangUpOnSilence),
	// and peerCheck how often that is looked at.
	peerTimeout = 25 * time.Second
	peerCheck   = 5 * time.Second
)

// keepAlive finds an idle connection whose other end is gone.
var keepAlive = net.KeepAliveConfig{Enable: true, Idle: 30 * time.Second, Interval: 10 * time.Second, Count: 3}

// refuseInside is a net.Dialer Control that refuses an internal address the
// operator has not opened (inside.refused): loopback, private, link-local,
// metadata and the other ranges netguard counts as inside, including an IPv4
// address carried in IPv6 (mapped, NAT64, 6to4). It sees the literal address
// being connected to, after DNS, so a name that answers outside for the
// verdict and inside for the dial (DNS rebinding) gains nothing. The
// control-plane link is the one dial that must reach inside, and it has its
// own.
func refuseInside(in inside) func(string, string, syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return fmt.Errorf("egress: unreadable address %q", address)
		}
		if in.refused(ap) {
			return &refusedAddr{addr: ap.Addr()}
		}
		return nil
	}
}

// refusedAddr is a dial the filter itself turned away at the address actually
// connected to: an internal one, one a block list covers (rule says which), or
// one on a threat list (list names it). It is a block, worded as one, never a
// site that failed to answer.
type refusedAddr struct {
	addr       netip.Addr
	list, rule string
}

func (e *refusedAddr) Error() string {
	switch {
	case e.list != "":
		return fmt.Sprintf("egress: %s is on threat list %s", e.addr, e.list)
	case e.rule != "":
		return fmt.Sprintf("egress: %s is on the %s", e.addr, e.rule)
	}
	return fmt.Sprintf("egress: %s is an internal address", e.addr)
}

// Dial is the origin dial for c: what it asked for, over the addresses the
// verdict judged, with the internal addresses the operator has not opened
// refused, and those of its block lists and the threat lists too: the verdict
// judged the name's addresses when it looked, and this judges the one actually
// connected to.
//
// A name whose addresses all fail is looked up once more, since a remembered
// answer may have moved, and tried again only when the answer is another one.
func (g *Guard) Dial(ctx context.Context, c *Client, network, addr string) (net.Conn, error) {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 0 || port > 65535 {
		return nil, fmt.Errorf("egress: no port in %q", addr)
	}
	addrs, err := g.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	conn, err := g.dialAny(ctx, c, network, addrs, port)
	var ra *refusedAddr
	if err == nil || ctx.Err() != nil || errors.As(err, &ra) || g == nil || g.Forget == nil {
		return conn, err
	}
	g.Forget(host)
	again, lerr := g.lookup(ctx, host)
	if lerr != nil || sameAddrs(addrs, again) {
		return nil, err
	}
	return g.dialAny(ctx, c, network, again, port)
}

// lookup is the addresses of host, through the guard's own resolver.
func (g *Guard) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	resolve := systemResolve
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a.Unmap()}, nil
	}
	if g != nil && g.Resolve != nil {
		resolve = g.Resolve
	}
	addrs, err := resolve(ctx, host)
	if err == nil && len(addrs) == 0 {
		err = notFound(host)
	}
	return addrs, err
}

func sameAddrs(a, b []netip.Addr) bool {
	if len(a) != len(b) {
		return false
	}
	have := map[netip.Addr]bool{}
	for _, x := range a {
		have[x] = true
	}
	for _, x := range b {
		if !have[x] {
			return false
		}
	}
	return true
}

// dialAny connects to the first of addrs that answers (Happy Eyeballs, RFC
// 8305): each gets a head start over the next (staggerOf), and one that fails
// hands over at once.
func (g *Guard) dialAny(ctx context.Context, c *Client, network string, addrs []netip.Addr, port int) (net.Conn, error) {
	var tries []netip.AddrPort
	var refused error
	control := g.control(c)
	for _, a := range addrs {
		ap := netip.AddrPortFrom(a, uint16(port))
		if err := control(network, ap.String(), nil); err != nil {
			refused = errors.Join(refused, err)
			continue
		}
		if len(tries) < connectTries {
			tries = append(tries, ap)
		}
	}
	if len(tries) == 0 {
		return nil, refused
	}
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	d := net.Dialer{KeepAliveConfig: keepAlive, Control: control}
	connect := d.DialContext
	if g != nil && g.connect != nil {
		connect = g.connect
	}
	type res struct {
		conn net.Conn
		err  error
	}
	got := make(chan res, len(tries))
	started := 0
	start := func() {
		ap := tries[started]
		started++
		go func() {
			conn, err := connect(ctx, network, ap.String())
			got <- res{conn, err}
		}()
	}
	start()
	stagger := time.NewTimer(staggerOf(tries, started))
	defer stagger.Stop()
	var worst error
	for failed := 0; failed < len(tries); {
		next := stagger.C
		if started == len(tries) {
			next = nil
		}
		select {
		case r := <-got:
			if r.err == nil {
				// The others are canceled; one that got through all the same
				// is closed.
				if late := started - failed - 1; late > 0 {
					go func() {
						for range late {
							if l := <-got; l.conn != nil {
								l.conn.Close()
							}
						}
					}()
				}
				if tc, ok := r.conn.(*net.TCPConn); ok {
					hangUpOnSilence(tc, peerCheck, peerTimeout)
				}
				return r.conn, nil
			}
			failed++
			worst = tellingErr(worst, r.err)
			if started < len(tries) {
				start()
				stagger.Reset(staggerOf(tries, started))
			}
		case <-next:
			start()
			stagger.Reset(staggerOf(tries, started))
		}
	}
	return nil, worst
}

// staggerOf is how long to wait before tries[next]: a moment when it is the
// first of its family, longer when an address of its family is being tried.
func staggerOf(tries []netip.AddrPort, next int) time.Duration {
	if next < len(tries) && !slices.ContainsFunc(tries[:next], func(ap netip.AddrPort) bool {
		return ap.Addr().Is4() == tries[next].Addr().Is4()
	}) {
		return familyStagger
	}
	return connectStagger
}

// control refuses, at the socket, what c must not be connected to.
func (g *Guard) control(c *Client) func(string, string, syscall.RawConn) error {
	var feeds *Feeds
	var in inside
	if g != nil {
		feeds = g.Feeds
		if g.State != nil {
			in = g.State.inside
		}
	}
	refuse := refuseInside(in)
	return func(network, address string, rc syscall.RawConn) error {
		if err := refuse(network, address, rc); err != nil {
			return err
		}
		ap, _ := netip.ParseAddrPort(address)
		a := ap.Addr().Unmap()
		if g != nil && g.State != nil {
			if rule, ok := g.State.blocked(c, a.String()); ok {
				return &refusedAddr{addr: a, rule: rule}
			}
		}
		if feeds != nil {
			if id, ok := feeds.Addr(a); ok {
				return &refusedAddr{addr: a, list: id}
			}
		}
		return nil
	}
}

// tellingErr keeps, of two addresses' failures, the one that says more about
// the site: that it refused, then that it did not answer, then that there was
// no way to it (which is often only one family missing here).
func tellingErr(a, b error) error {
	rank := func(err error) int {
		switch {
		case err == nil:
			return 0
		case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.EADDRNOTAVAIL):
			return 1
		case isTimeout(err):
			return 3
		case errors.Is(err, syscall.ECONNREFUSED):
			return 4
		}
		return 2
	}
	if rank(b) > rank(a) {
		return b
	}
	return a
}
