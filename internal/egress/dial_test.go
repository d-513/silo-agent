package egress

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRefuseInternal(t *testing.T) {
	for _, addr := range []string{
		"127.0.0.1:80", "10.213.1.1:8888", "192.168.1.1:443", "169.254.169.254:80",
		"100.100.100.200:80", "0.0.0.0:22", "[::1]:80", "[::ffff:127.0.0.1]:80",
		"[64:ff9b::a00:1]:80", // NAT64 of 10.0.0.1
		"[2002:a00:1::]:80",   // 6to4 of 10.0.0.1
		"[fe80::1]:80", "[fd00::1]:80",
	} {
		if err := refuseInside(inside{})("tcp", addr, nil); err == nil {
			t.Errorf("refuseInside(%s) let it through", addr)
		}
	}
	for _, addr := range []string{"1.1.1.1:443", "[2606:4700:4700::1111]:443"} {
		if err := refuseInside(inside{})("tcp", addr, nil); err != nil {
			t.Errorf("refuseInside(%s) = %v", addr, err)
		}
	}
}

func TestOriginDialRefusesLoopback(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if c, err := (*Guard)(nil).Dial(context.Background(), nil, "tcp", ln.Addr().String()); err == nil {
		c.Close()
		t.Fatal("the origin dial reached loopback")
	} else if !strings.Contains(err.Error(), "internal address") {
		t.Errorf("err = %v", err)
	}
}

// The verdict and the dial each ask for the name's addresses: one that answers
// outside for the first and inside for the second (DNS rebinding) is still
// refused, because the dial checks the address it connects to.
func TestSOCKSRebindIsRefusedAtTheDial(t *testing.T) {
	s, _ := NewState(testApply(t))
	b1 := s.Client(netip.MustParseAddr("10.213.1.1")) // Other protocols on
	g := NewGuard(s, nil, nil)
	asked := 0
	g.Resolve = func(context.Context, string) ([]netip.Addr, error) {
		if asked++; asked == 1 {
			return []netip.Addr{netip.MustParseAddr("93.184.215.14")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	inside := originEcho(t)
	defer inside.Close()
	_, port, _ := net.SplitHostPort(inside.Addr().String())

	socks := &SOCKS{Client: func(_, _ netip.Addr) *Client { return b1 }, Guard: func() *Guard { return g }}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go socks.Serve(ctx, ln)

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = conn.Write([]byte{5, 1, 0})
	greet := make([]byte, 2)
	if _, err := io.ReadFull(conn, greet); err != nil || greet[1] != 0 {
		t.Fatalf("greeting %v: %v", greet, err)
	}
	var p int
	for _, r := range port {
		p = p*10 + int(r-'0')
	}
	name := "localhost"
	req := append([]byte{5, 1, 0, 3, byte(len(name))}, name...)
	req = append(req, byte(p>>8), byte(p))
	_, _ = conn.Write(req)
	reply := make([]byte, 10)
	if _, err := io.ReadFull(conn, reply); err != nil {
		t.Fatal(err)
	}
	// Refused at the dial is the filter's ruleset, not a host that is down.
	if reply[1] != socksNotAllowed {
		t.Errorf("reply code %d, want %d (not allowed: refused at the dial)", reply[1], socksNotAllowed)
	}
}

// The control plane is found through the engine's own DNS, not through the
// outside resolvers every other lookup of the gateway goes to: as a container
// on the gateway's network its name is the engine's to answer.
func TestControlPlaneIsDialedThroughTheEnginesResolver(t *testing.T) {
	prev := net.DefaultResolver
	t.Cleanup(func() { net.DefaultResolver = prev })
	net.DefaultResolver = New(Config{}).Resolver()
	d := cpDialer()
	if d.Resolver == nil || d.Resolver == net.DefaultResolver || d.Resolver.Dial != nil {
		t.Fatalf("the control plane's dialer resolves through %+v", d.Resolver)
	}
}

// A name may answer with an address the lists allow for the verdict and one
// they do not for the dial, so the lists are asked again about the address
// actually connected to, and the refusal says whose list it was.
func TestTheDialAsksTheBlockLists(t *testing.T) {
	a := testApply(t)
	a.Bots[0].Lists.Block = []string{"9.9.9.0/24"}
	a.Operator.Block = []string{"8.8.8.8"}
	s, err := NewState(a)
	if err != nil {
		t.Fatal(err)
	}
	b1, b2 := s.Client(netip.MustParseAddr("10.213.1.1")), s.Client(netip.MustParseAddr("10.213.3.1"))
	for _, tc := range []struct {
		c     *Client
		addr  string
		whose string
	}{{b1, "9.9.9.7", "Bot"}, {b2, "9.9.9.7", ""}, {b1, "8.8.8.8", "operator"}, {b2, "::ffff:8.8.8.8", "operator"}} {
		answers := [][]netip.Addr{{netip.MustParseAddr("1.1.1.1")}, {netip.MustParseAddr(tc.addr)}}
		g := NewGuard(s, nil, nil)
		g.Resolve = func(context.Context, string) ([]netip.Addr, error) {
			out := answers[0]
			if len(answers) > 1 {
				answers = answers[1:]
			}
			return out, nil
		}
		g.Forget = func(string) {}
		var tried []string
		g.connect = func(_ context.Context, _, addr string) (net.Conn, error) {
			tried = append(tried, addr)
			return nil, syscall.ECONNREFUSED
		}
		_, err := g.Dial(context.Background(), tc.c, "tcp", "site.example:443")
		var ra *refusedAddr
		if got := errors.As(err, &ra); got != (tc.whose != "") {
			t.Errorf("%s: %v", tc.addr, err)
			continue
		}
		if tc.whose == "" {
			if len(tried) != 2 {
				t.Errorf("%s: tried %v", tc.addr, tried)
			}
			continue
		}
		if len(tried) != 1 {
			t.Errorf("%s: tried %v, want only the first", tc.addr, tried)
		}
		f := upstreamFailure("", "site.example", 443, err)
		if f.reason != "blocked_host" || f.status != 403 || !strings.Contains(strings.ToLower(f.text), strings.ToLower(tc.whose)) {
			t.Errorf("%s: %+v", tc.addr, f)
		}
	}
}
