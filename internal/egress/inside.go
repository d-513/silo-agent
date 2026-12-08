package egress

import (
	"net/netip"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/netguard"
)

// inside is what of the operator's own network a client may reach: the
// operator's egress.block_private and egress.allow. The zero value is the
// default, closed with no exceptions: nothing internal is reachable.
type inside struct {
	// open makes every internal address reachable but the sensitive ones,
	// which only an exception opens.
	open  bool
	allow []netguard.Exception
	// never are the ranges no setting opens: the pool the clients' networks
	// come from, so one Bot never reaches another's box.
	never []netip.Prefix
}

// sensitive are the internal ranges "open" alone does not open: link-local
// (where the cloud metadata services answer, 169.254.169.254) and the
// metadata addresses that are elsewhere. Listing one in egress.allow opens it.
var sensitive = []netip.Prefix{
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud's metadata
	netip.MustParsePrefix("fd00:ec2::254/128"),  // AWS's metadata over IPv6
}

// newInside reads the apply's internal section. An entry that does not parse
// opens nothing (the CP validates what it sends; this is the gateway not
// trusting it).
func newInside(m *v1.EgressInternal) inside {
	in := inside{open: m.GetOpen()}
	for _, s := range m.GetAllow() {
		if e, err := netguard.ParseAllow(s); err == nil {
			in.allow = append(in.allow, e...)
		}
	}
	for _, s := range m.GetNever() {
		if p, err := netip.ParsePrefix(s); err == nil {
			in.never = append(in.never, p.Masked())
		}
	}
	return in
}

// refused reports whether a connection to ap must not be made. A public
// address is never refused here (the lists and the feeds judge it).
// Loopback and the unspecified address are the gateway's own and stay
// refused, as does every never range; past those an exception opens an
// address, and "open" opens what is not sensitive.
func (in inside) refused(ap netip.AddrPort) bool {
	a := carried(ap.Addr().Unmap())
	if !a.IsValid() {
		return true
	}
	if !netguard.Internal(a) {
		return false
	}
	if a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() {
		return true
	}
	for _, p := range in.never {
		if p.Contains(a) {
			return true
		}
	}
	for _, e := range in.allow {
		if e.Prefix.Contains(a) && (e.Port == 0 || e.Port == ap.Port()) {
			return false
		}
	}
	if !in.open {
		return true
	}
	for _, p := range sensitive {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

var (
	nat64  = netip.MustParsePrefix("64:ff9b::/96")
	sixTo4 = netip.MustParsePrefix("2002::/16")
)

// carried is the IPv4 address an IPv6 one carries (NAT64, 6to4), which is
// where its packets end up, so it is judged instead; any other is itself.
func carried(a netip.Addr) netip.Addr {
	if !a.Is6() {
		return a
	}
	b := a.As16()
	switch {
	case nat64.Contains(a):
		return netip.AddrFrom4([4]byte(b[12:16]))
	case sixTo4.Contains(a):
		return netip.AddrFrom4([4]byte(b[2:6]))
	}
	return a
}
