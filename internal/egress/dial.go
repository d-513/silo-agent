package egress

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// originTimeout bounds one dial to what a client asked for.
const originTimeout = 30 * time.Second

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
// connected to: an internal one, or one on a threat list (list names it). It
// is a block, worded as one, never a site that failed to answer.
type refusedAddr struct {
	addr netip.Addr
	list string
}

func (e *refusedAddr) Error() string {
	if e.list != "" {
		return fmt.Sprintf("egress: %s is on threat list %s", e.addr, e.list)
	}
	return fmt.Sprintf("egress: %s is an internal address", e.addr)
}

// Dial is the origin dial: what the client asked for, with the internal
// addresses the operator has not opened refused and the threat lists'
// addresses too: the verdict judged the name's addresses when it looked,
// and this judges the one actually connected to.
func (g *Guard) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	var feeds *Feeds
	var in inside
	if g != nil {
		feeds = g.Feeds
		if g.State != nil {
			in = g.State.inside
		}
	}
	refuse := refuseInside(in)
	d := net.Dialer{Timeout: originTimeout, Control: func(network, address string, c syscall.RawConn) error {
		if err := refuse(network, address, c); err != nil {
			return err
		}
		if feeds == nil {
			return nil
		}
		ap, _ := netip.ParseAddrPort(address)
		if id, ok := feeds.Addr(ap.Addr()); ok {
			return &refusedAddr{addr: ap.Addr(), list: id}
		}
		return nil
	}}
	return d.DialContext(ctx, network, addr)
}
