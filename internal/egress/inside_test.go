package egress

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	v1 "silo.agent/gen/silo/v1"
)

// What of the operator's own network a client reaches: nothing by default;
// an exception opens its address (and port); "open" opens every internal
// address but link-local and metadata; loopback and the clients' own pool
// never open, however it is spelled.
func TestInsideOpensOnlyWhatTheOperatorSaid(t *testing.T) {
	closed := newInside(nil)
	listed := newInside(&v1.EgressInternal{
		Allow: []string{"192.168.1.0/24", "10.0.4.20:8080", "169.254.169.254", "not an address"},
		Never: []string{"10.213.0.0/16"},
	})
	open := newInside(&v1.EgressInternal{Open: true, Never: []string{"10.213.0.0/16"}})
	openAll := newInside(&v1.EgressInternal{Open: true, Allow: []string{"10.213.0.0/16", "127.0.0.1"}, Never: []string{"10.213.0.0/16"}})

	cases := []struct {
		addr                 string
		closed, listed, open bool // refused?
	}{
		{"1.1.1.1:443", false, false, false},
		{"192.168.1.5:80", true, false, false},
		{"192.168.2.5:80", true, true, false},
		{"10.0.4.20:8080", true, false, false},
		{"10.0.4.20:22", true, true, false},
		{"100.101.102.103:443", true, true, false}, // Tailscale
		{"[fd12::1]:80", true, true, false},
		{"169.254.169.254:80", true, false, true}, // metadata: only an exception opens it
		{"169.254.1.1:80", true, true, true},
		{"100.100.100.200:80", true, true, true},
		{"[fe80::1]:80", true, true, true},
		{"10.213.3.1:22", true, true, true}, // another Bot's network
		{"127.0.0.1:80", true, true, true},
		{"0.0.0.0:80", true, true, true},
		{"[::1]:80", true, true, true},
		{"[::ffff:127.0.0.1]:80", true, true, true},
		{"[64:ff9b::7f00:1]:80", true, true, true},     // NAT64 of loopback
		{"[2002:ad5:301::]:80", true, true, true},      // 6to4 of 10.213.3.1
		{"[64:ff9b::c0a8:105]:80", true, false, false}, // NAT64 of 192.168.1.5
	}
	for _, c := range cases {
		ap := netip.MustParseAddrPort(c.addr)
		if got := closed.refused(ap); got != c.closed {
			t.Errorf("closed: refused(%s) = %v", c.addr, got)
		}
		if got := listed.refused(ap); got != c.listed {
			t.Errorf("listed: refused(%s) = %v", c.addr, got)
		}
		if got := open.refused(ap); got != c.open {
			t.Errorf("open: refused(%s) = %v", c.addr, got)
		}
	}
	for _, addr := range []string{"10.213.3.1:80", "127.0.0.1:80"} {
		if !openAll.refused(netip.MustParseAddrPort(addr)) {
			t.Errorf("an exception opened %s", addr)
		}
	}
}

// The verdict and the dial read the same setting: an opened address passes
// the verdict, and the dial refuses what is not opened.
func TestOpenedAddressPassesTheVerdict(t *testing.T) {
	a := testApply(t)
	a.Internal = &v1.EgressInternal{Allow: []string{"192.168.1.0/24"}, Never: []string{"10.213.0.0/16"}}
	s, _ := NewState(a)
	g := NewGuard(s, nil, nil)
	g.Resolve = func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "nas.lan" {
			return []netip.Addr{netip.MustParseAddr("192.168.1.5")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("10.1.2.3")}, nil
	}
	b2 := s.Client(netip.MustParseAddr("10.213.3.1"))
	ctx := context.Background()
	for _, host := range []string{"nas.lan", "192.168.1.5"} {
		if v := g.Check(ctx, Request{Client: b2, Host: host, Port: 80, Proto: "http", Method: "GET"}); v.Block {
			t.Errorf("%s: %+v", host, v)
		}
	}
	for _, host := range []string{"other.lan", "10.213.1.1", "127.0.0.1"} {
		if v := g.Check(ctx, Request{Client: b2, Host: host, Port: 80, Proto: "http", Method: "GET"}); !v.Block || v.Reason != "private" {
			t.Errorf("%s was not refused: %+v", host, v)
		}
	}
	var refused *refusedAddr
	if _, err := g.Dial(ctx, nil, "tcp", "10.1.2.3:80"); !errors.As(err, &refused) {
		t.Errorf("the dial to an address that was not opened: %v", err)
	}
}
