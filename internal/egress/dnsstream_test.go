package egress

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// pageOf asks for a page's names all at once and says how long the slowest
// took.
func pageOf(t *testing.T, a *asker, page string) time.Duration {
	t.Helper()
	begin := time.Now()
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			name := fmt.Sprintf("n%d.%s.example", i, page)
			if got, err := a.ask(context.Background(), name); err != nil || len(got.addrs) != 1 || got.addrs[0] != labAddr {
				t.Errorf("%s: %v, %v", name, got.addrs, err)
			}
		})
	}
	wg.Wait()
	return time.Since(begin)
}

// A router limits how much one address asks over UDP: past that it answers
// with nothing, marked as cut short, or not at all. The gateway is one address
// however many Bots it serves, and a page is forty names; it goes over to one
// TCP connection, and stays there.
func TestAResolverThatLimitsUDPIsAskedOverTCP(t *testing.T) {
	for _, drops := range []int32{2, 1} { // every other question, or every one
		var udp, conns atomic.Int32
		srv := nameServer(t, func(network string, q dnsmessage.Question) *dnsmessage.Message {
			if network == "udp" {
				if udp.Add(1)%drops == 0 {
					return nil
				}
				return &dnsmessage.Message{Header: dnsmessage.Header{Truncated: true}}
			}
			return aRecords(q, labAddr)
		})
		a := askerOf(srv)
		a.v6 = nil
		a.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if network == "tcp" {
				conns.Add(1)
			}
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		if d := pageOf(t, a, "first"); d > 1500*time.Millisecond {
			t.Errorf("the first page took %s", d)
		}
		asked := udp.Load()
		if d := pageOf(t, a, "second"); d > 500*time.Millisecond {
			t.Errorf("the second page took %s", d)
		}
		if n := udp.Load() - asked; n != 0 || conns.Load() != 1 {
			t.Errorf("%d more questions over UDP, %d connections", n, conns.Load())
		}
	}
}

// A resolver that answers over UDP alone is asked so however much is lost, and
// one that takes a connection for each question still answers every one.
func TestResolversThatDoTCPBadly(t *testing.T) {
	var n atomic.Int32
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go func() {
		buf := make([]byte, 4096)
		for {
			k, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if n.Add(1) == 1 {
				continue // lost
			}
			_, _ = pc.WriteTo(answerTo(buf[:k], labAddr), from)
		}
	}()
	a := askerOf(pc.LocalAddr().String())
	a.v6 = nil
	begin := time.Now()
	if got, err := a.ask(context.Background(), "site.example"); err != nil || got.addrs[0] != labAddr {
		t.Fatalf("UDP alone: %v, %v", got, err)
	}
	if d := time.Since(begin); d > 2*time.Second {
		t.Errorf("a lost packet cost %s", d)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var l [2]byte
				if _, err := io.ReadFull(c, l[:]); err != nil {
					return
				}
				q := make([]byte, int(l[0])<<8|int(l[1]))
				if _, err := io.ReadFull(c, q); err != nil {
					return
				}
				b := answerTo(q, labAddr)
				_, _ = c.Write(append([]byte{byte(len(b) >> 8), byte(len(b))}, b...))
			}()
		}
	}()
	a = askerOf(ln.Addr().String())
	a.v6 = nil
	a.upstreams.list[0].prefer(true, "is tested")
	if d := pageOf(t, a, "single"); d > time.Second {
		t.Errorf("one question a connection: %s", d)
	}
}

// answerTo is a resolver's answer to the packed question b.
func answerTo(b []byte, addr netip.Addr) []byte {
	var p dnsmessage.Parser
	h, err := p.Start(b)
	if err != nil {
		return nil
	}
	q, err := p.Question()
	if err != nil {
		return nil
	}
	m := aRecords(q, addr)
	m.Header.ID, m.Header.Response, m.Questions = h.ID, true, []dnsmessage.Question{q}
	out, _ := m.Pack()
	return out
}

// A connection the resolver closes while it sits idle is made again for the
// next question, and one that leads nowhere any more does not hold up the rest.
func TestTheDNSConnectionIsMadeAgain(t *testing.T) {
	var mu sync.Mutex
	var open []net.Conn
	srv := nameServer(t, func(network string, q dnsmessage.Question) *dnsmessage.Message { return aRecords(q, labAddr) })
	a := askerOf(srv)
	a.v6 = nil
	a.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err == nil && network == "tcp" {
			mu.Lock()
			open = append(open, c)
			mu.Unlock()
		}
		return c, err
	}
	a.upstreams.list[0].prefer(true, "is tested")
	for i := range 3 {
		begin := time.Now()
		if _, err := a.ask(context.Background(), fmt.Sprintf("n%d.example", i)); err != nil || time.Since(begin) > 300*time.Millisecond {
			t.Fatalf("question %d: %v after %s", i, err, time.Since(begin))
		}
		mu.Lock()
		if len(open) != i+1 {
			t.Fatalf("%d connections for %d questions", len(open), i+1)
		}
		open[i].Close()
		mu.Unlock()
	}
}
