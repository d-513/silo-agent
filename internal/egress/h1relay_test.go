package egress

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/http2"
)

// h1Origin is a TLS origin that hands every connection to serve, numbered from
// one.
func h1Origin(t *testing.T, ca *CA, serve func(n int32, c *tls.Conn, br *bufio.Reader)) (string, *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	cfg := &tls.Config{GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
		return ca.Cert(h.ServerName, time.Now())
	}}
	conns := &atomic.Int32{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				tc := tls.Server(c, cfg)
				defer tc.Close()
				if tc.Handshake() == nil {
					serve(conns.Add(1), tc, bufio.NewReader(tc))
				}
			}()
		}
	}()
	return ln.Addr().String(), conns
}

// h1Box is a box's connection to an origin that serve plays.
func h1Box(t *testing.T, serve func(n int32, c *tls.Conn, br *bufio.Reader)) (*tls.Conn, *bufio.Reader, *eventLog) {
	t.Helper()
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	origin, _ := h1Origin(t, ca, serve)
	gw, _, log, _ := gatewayTo(t, a, origin, ModeTLS)
	tc := tlsVia(t, gw, "origin.test", ca)
	return tc, bufio.NewReader(tc), log
}

const getRoot = "GET / HTTP/1.1\r\nHost: origin.test\r\n\r\n"

// An answer's headers reach the box as they come, and every event of a stream
// after them: they waited for the body's first bytes, so a page that opens an
// event stream, or polls, spun until something happened.
func TestAnswerHeadersDoNotWaitForTheBody(t *testing.T) {
	more := make(chan string)
	tc, br, _ := h1Box(t, func(_ int32, c *tls.Conn, br *bufio.Reader) {
		if _, err := headBytes(br); err != nil {
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
		for m := range more {
			_, _ = fmt.Fprintf(c, "%x\r\n%s\r\n", len(m), m)
		}
		_, _ = io.WriteString(c, "0\r\n\r\n")
	})
	_, _ = io.WriteString(tc, getRoot)
	_ = tc.SetReadDeadline(time.Now().Add(2 * time.Second))
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("no headers while the body is quiet: %v", err)
	}
	buf := make([]byte, 64)
	for _, m := range []string{"data: one\n\n", "data: two\n\n"} {
		more <- m
		_ = tc.SetReadDeadline(time.Now().Add(2 * time.Second))
		if n, err := resp.Body.Read(buf); string(buf[:n]) != m {
			t.Fatalf("got %q (%v), want %q at once", buf[:n], err, m)
		}
	}
	close(more)
	if rest, err := io.ReadAll(resp.Body); err != nil || len(rest) != 0 {
		t.Fatalf("the stream ended with %q, %v", rest, err)
	}
}

// The same the other way: a part of a streamed upload goes out when it comes.
func TestAStreamedUploadIsNotHeld(t *testing.T) {
	parts := make(chan string, 4)
	tc, br, _ := h1Box(t, func(_ int32, c *tls.Conn, br *bufio.Reader) {
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		buf := make([]byte, 64)
		for {
			n, err := req.Body.Read(buf)
			if n > 0 {
				parts <- string(buf[:n])
			}
			if err != nil {
				break
			}
		}
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
	})
	_, _ = io.WriteString(tc, "POST / HTTP/1.1\r\nHost: origin.test\r\nTransfer-Encoding: chunked\r\n\r\n")
	for _, m := range []string{"one", "two"} {
		_, _ = fmt.Fprintf(tc, "%x\r\n%s\r\n", len(m), m)
		select {
		case got := <-parts:
			if got != m {
				t.Fatalf("the origin read %q, want %q", got, m)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%q was held back", m)
		}
	}
	_, _ = io.WriteString(tc, "0\r\n\r\n")
	readOK(t, br)
}

// A browser opens connections ahead of need. One whose origin meanwhile closed
// its side must still serve the request that comes: the box sees its own
// connection open and takes a failure on it for a broken site.
func TestAPreconnectWhoseOriginLeftStillServes(t *testing.T) {
	tc, br, _ := h1Box(t, func(n int32, c *tls.Conn, br *bufio.Reader) {
		if n == 1 {
			return
		}
		serveHeads(c, make(chan string, 8))
	})
	time.Sleep(200 * time.Millisecond)
	_, _ = io.WriteString(tc, "POST /x HTTP/1.1\r\nHost: origin.test\r\nContent-Length: 4\r\n\r\nbody")
	readOK(t, br)
}

// A request that crosses with the origin closing its connection (accepted,
// never answered) is made again.
func TestARequestOnADyingConnectionIsMadeAgain(t *testing.T) {
	tc, br, _ := h1Box(t, func(n int32, c *tls.Conn, br *bufio.Reader) {
		if n < 3 {
			_, _ = headBytes(br)
			return
		}
		serveHeads(c, make(chan string, 8))
	})
	_, _ = io.WriteString(tc, getRoot)
	readOK(t, br)
}

// A box that leaves ends its request at the origin too: a page that was
// closed must not leave its requests running, or its Bot runs out of
// connections.
func TestABoxThatLeavesEndsItsRequest(t *testing.T) {
	got, gone := make(chan struct{}, 1), make(chan error, 1)
	tc, _, _ := h1Box(t, func(_ int32, c *tls.Conn, br *bufio.Reader) {
		if _, err := headBytes(br); err != nil {
			return
		}
		got <- struct{}{}
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, err := br.ReadByte()
		gone <- err
	})
	_, _ = io.WriteString(tc, getRoot)
	<-got
	tc.Close()
	if err := <-gone; isDeadline(err) {
		t.Fatal("the origin was still working on it five seconds after the box left")
	}
}

// An origin may answer while the request is still being sent, turning an
// upload down: its answer reaches the box.
func TestAnEarlyAnswerToAnUpload(t *testing.T) {
	tc, br, _ := h1Box(t, func(_ int32, c *tls.Conn, br *bufio.Reader) {
		_, _ = headBytes(br)
		_, _ = io.WriteString(c, "HTTP/1.1 413 Too Large\r\nContent-Length: 4\r\nConnection: close\r\n\r\nnope")
		_ = c.CloseWrite()
		_, _ = io.Copy(io.Discard, io.LimitReader(br, 1<<20))
	})
	const size = 8 << 20
	go func() {
		_, _ = fmt.Fprintf(tc, "POST / HTTP/1.1\r\nHost: origin.test\r\nContent-Length: %d\r\n\r\n", size)
		_, _ = io.Copy(tc, io.LimitReader(zeros{}, size))
	}()
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	if body, err := io.ReadAll(resp.Body); resp.StatusCode != 413 || string(body) != "nope" || err != nil {
		t.Fatalf("%d %q %v", resp.StatusCode, body, err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// An answer that breaks off must not pass for a whole one, and one that ends
// with its connection is whole.
func TestABrokenAnswerIsNotAWholeOne(t *testing.T) {
	for _, tc := range []struct{ name, answer string }{
		{"short of its length", "HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\npart"},
		{"cut between chunks", "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n4\r\npart\r\n"},
	} {
		c, br, _ := h1Box(t, func(_ int32, c *tls.Conn, br *bufio.Reader) {
			_, _ = headBytes(br)
			_, _ = io.WriteString(c, tc.answer)
		})
		_, _ = io.WriteString(c, getRoot)
		resp, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatal(err)
		}
		if body, err := io.ReadAll(resp.Body); err == nil || string(body) != "part" {
			t.Errorf("%s: read as %q, %v", tc.name, body, err)
		}
	}
	c, br, _ := h1Box(t, func(_ int32, c *tls.Conn, br *bufio.Reader) {
		_, _ = headBytes(br)
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\nall of it")
	})
	_, _ = io.WriteString(c, getRoot)
	all, err := io.ReadAll(br)
	if err != nil || !strings.HasSuffix(string(all), "\r\n\r\nall of it") {
		t.Errorf("an answer ended by its connection: %q, %v (want its TLS closing alert)", all, err)
	}
}

// What servers send and browsers take goes through as it was sent.
func TestOddAnswersGoThrough(t *testing.T) {
	for _, head := range []string{
		"HTTP/1.1 200\r\nContent-Length: 2\r\n\r\n",
		"HTTP/1.1  200  Fine, thanks\r\nContent-Length: 2\r\n\r\n",
		"HTTP/1.1 200 OK\r\nServer : spaced\r\nX-Bytes: caf\xe9 \x01\r\ncontent-length: 2\r\n\r\n",
		"HTTP/1.1 200 OK\r\nno colon here\r\nContent-Length: 2\r\nContent-Length: 2\r\n\r\n",
		"HTTP/1.1 299 Odd\nContent-Length: 2\n\n",
	} {
		c, br, _ := h1Box(t, func(_ int32, c *tls.Conn, br *bufio.Reader) {
			_, _ = headBytes(br)
			_, _ = io.WriteString(c, head+"ok")
			_, _ = br.ReadByte()
		})
		_, _ = io.WriteString(c, getRoot)
		h, err := readHead(br)
		if err != nil {
			t.Errorf("%q: %v", head, err)
			continue
		}
		want, _ := readHead(bufio.NewReader(strings.NewReader(head)))
		if h.line != want.line {
			t.Errorf("%q: its first line became %q", head, h.line)
		}
		body := make([]byte, 2)
		if _, err := io.ReadFull(br, body); err != nil || string(body) != "ok" {
			t.Errorf("%q: body %q, %v", head, body, err)
		}
	}
}

// A path is the origin's to read, whatever is in it: net/http refused some
// that browsers send.
func TestARequestsPathGoesAsItIs(t *testing.T) {
	for _, path := range []string{"/100%", "/a%zz?b=%", "//double", "/a|b?c=[d]&e={f}", "/zażółć"} {
		heads := make(chan string, 1)
		c, br, _ := h1Box(t, func(_ int32, c *tls.Conn, _ *bufio.Reader) {
			br := bufio.NewReader(c)
			h, _ := headBytes(br)
			heads <- string(h)
			_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
		})
		_, _ = fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: origin.test\r\n\r\n", path)
		readOK(t, br)
		if h := <-heads; !strings.HasPrefix(h, "GET "+path+" HTTP/1.1\r\n") {
			t.Errorf("%q went out as %q", path, h)
		}
	}
}

// A request two readers could take differently is refused in words, not passed
// on and not dropped.
func TestAmbiguousRequestsAreRefused(t *testing.T) {
	for _, req := range []string{
		"GET / HTTP/1.1\r\nHost: origin.test\r\nHost: other.test\r\n\r\n",
		"POST / HTTP/1.1\r\nHost: origin.test\r\nContent-Length: 1\r\nContent-Length: 2\r\n\r\nab",
		"POST / HTTP/1.1\r\nHost: origin.test\r\nTransfer-Encoding : chunked\r\n\r\n0\r\n\r\n",
		"GET / HTTP/1.1\r\nHost: origin.test\r\n folded: x\r\n\r\n",
		"GARBAGE\r\n\r\n",
	} {
		c, br, _ := h1Box(t, func(_ int32, c *tls.Conn, br *bufio.Reader) { serveHeads(c, make(chan string, 8)) })
		_, _ = io.WriteString(c, req)
		resp, err := http.ReadResponse(br, nil)
		if err != nil || resp.StatusCode != 400 || resp.Header.Get("X-Silo-Filter") != "bad_request" {
			t.Errorf("%q: %+v, %v", req, resp, err)
		}
	}
}

// Where a secret goes the answer is read for the real value, and an origin
// that encodes it all the same is decoded: every encoding, chunked or not,
// and one that is cut short stays broken.
func TestEncodedAnswersAreReadForSecrets(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	var z bytes.Buffer
	zw := gzip.NewWriter(&z)
	_, _ = io.WriteString(zw, "you are ghp_REALVALUE1111111111")
	_ = zw.Close()
	body := z.Bytes()
	for _, tc := range []struct {
		name, head string
		body       []byte
		broken     bool
	}{
		{"sized", fmt.Sprintf("Content-Encoding: gzip\r\nContent-Length: %d\r\n", len(body)), body, false},
		{"chunked", "Content-Encoding: gzip\r\nTransfer-Encoding: chunked\r\n", []byte(fmt.Sprintf("%x\r\n%s\r\n0\r\n\r\n", len(body), body)), false},
		{"cut", fmt.Sprintf("Content-Encoding: gzip\r\nContent-Length: %d\r\n", len(body)), body[:len(body)-12], true},
	} {
		origin, _ := h1Origin(t, ca, func(_ int32, c *tls.Conn, br *bufio.Reader) {
			_, _ = headBytes(br)
			_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\n"+tc.head+"\r\n")
			_, _ = c.Write(tc.body)
		})
		gw, _, _, _ := gatewayTo(t, a, origin, ModeTLS)
		c := tlsVia(t, gw, "api.github.com", ca)
		_, _ = io.WriteString(c, "GET / HTTP/1.1\r\nHost: api.github.com\r\n\r\n")
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		got, err := io.ReadAll(resp.Body)
		if (err != nil) != tc.broken || !tc.broken && string(got) != "you are ghp_SURROGATE0000000000" || resp.Header.Get("Content-Encoding") != "" {
			t.Errorf("%s: %q, %v", tc.name, got, err)
		}
	}
}

// A tunnel whose one side is done carries the rest of the other's, as
// protocols that half-close need, and one that broke ends on both.
func TestATunnelHalfCloses(t *testing.T) {
	pair := func() (net.Conn, net.Conn) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		a, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		b, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { a.Close(); b.Close() })
		_ = a.SetDeadline(time.Now().Add(5 * time.Second))
		return a, b
	}
	box, client := pair()
	origin, up := pair()
	over := make(chan struct{})
	go func() { splice(client, client, up); close(over) }()
	_, _ = io.WriteString(box, "question")
	_ = box.(*net.TCPConn).CloseWrite()
	if q, err := io.ReadAll(origin); string(q) != "question" || err != nil {
		t.Fatalf("the origin read %q, %v", q, err)
	}
	_, _ = io.WriteString(origin, "answer")
	origin.Close()
	if a, err := io.ReadAll(box); string(a) != "answer" || err != nil {
		t.Fatalf("the box read %q, %v", a, err)
	}
	<-over

	box, client = pair()
	origin, up = pair()
	go splice(client, client, up)
	_ = origin.(*net.TCPConn).SetLinger(0)
	origin.Close()
	if _, err := box.Read(make([]byte, 1)); err == nil || isDeadline(err) {
		t.Fatalf("the box's side of a tunnel that broke: %v", err)
	}
}

// A client that speaks nothing but HTTP/2 is told in HTTP/2 why its site
// cannot be reached; its handshake used to fail, which says nothing.
func TestAnH2OnlyBoxIsToldWhy(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	dead := func(context.Context, string, string) (net.Conn, error) { return nil, syscall.ECONNREFUSED }
	for _, tc := range []struct {
		host, reason string
		status       int
	}{{"origin.test", "refused", 502}, {"ads.example", "blocked_host", 403}} {
		p, _, _ := testProxyWith(t, nil, a)
		p.Dial = dead
		gw := serveProxy(t, p, ModeTLS)
		tr := &http2.Transport{DialTLSContext: func(ctx context.Context, _, _ string, _ *tls.Config) (net.Conn, error) {
			raw, err := net.Dial("tcp", gw)
			if err != nil {
				return nil, err
			}
			c := tls.Client(raw, &tls.Config{ServerName: tc.host, RootCAs: ca.Pool(), NextProtos: []string{"h2"}})
			return c, c.HandshakeContext(ctx)
		}}
		resp, err := (&http.Client{Transport: tr, Timeout: 5 * time.Second}).Get("https://" + tc.host + "/")
		if err != nil {
			t.Errorf("%s: %v", tc.host, err)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != tc.status || resp.Header.Get("X-Silo-Filter") != tc.reason || !strings.Contains(string(body), "Silo network filter") {
			t.Errorf("%s: %d %q %q", tc.host, resp.StatusCode, resp.Header.Get("X-Silo-Filter"), body)
		}
	}
}

// A connection past the Bot's share waits for one of its others to end; it was
// closed without a word, which a page opening many at once met as errors.
func TestAConnectionPastTheShareWaits(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	origin, _, _ := keptOrigin(t, ca)
	p, _, _ := testProxyWith(t, origin, a)
	p.Roots = ca.Pool()
	p.Slots = newSlots()
	p.Slots.max = 1
	gw := serveProxy(t, p, ModeTLS)
	first := tlsVia(t, gw, "origin.test", ca)
	go func() { time.Sleep(300 * time.Millisecond); first.Close() }()
	second := tlsVia(t, gw, "origin.test", ca)
	_, _ = io.WriteString(second, getRoot)
	readOK(t, bufio.NewReader(second))
}

// shakyListener fails an Accept in three.
type shakyListener struct {
	net.Listener
	n atomic.Int32
}

func (l *shakyListener) Accept() (net.Conn, error) {
	if l.n.Add(1)%3 == 1 {
		return nil, &net.OpError{Op: "accept", Err: syscall.EMFILE}
	}
	return l.Listener.Accept()
}

// An Accept that fails in passing is tried again: it ended the gateway, and
// with it every Bot's network, until the container came back.
func TestAFailedAcceptIsNotTheEnd(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() {
		ended <- serveConns(make(chan struct{}), &shakyListener{Listener: ln}, "a test", func(c net.Conn) { _, _ = io.WriteString(c, "hi") })
	}()
	for range 5 {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		if b, err := io.ReadAll(c); string(b) != "hi" || err != nil {
			t.Fatalf("%q, %v", b, err)
		}
		c.Close()
	}
	ln.Close()
	if err := <-ended; !errors.Is(err, net.ErrClosed) {
		t.Fatalf("ended with %v", err)
	}
}

// An answer in a transfer coding the gateway does not undo cannot be read for a
// secret's real value, so it is not passed on; and a box's leave to use one is
// not.
func TestACodedTransferDoesNotHideASecret(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	var z bytes.Buffer
	zw := gzip.NewWriter(&z)
	_, _ = io.WriteString(zw, "you are ghp_REALVALUE1111111111")
	_ = zw.Close()
	heads := make(chan string, 1)
	origin, _ := h1Origin(t, ca, func(_ int32, c *tls.Conn, br *bufio.Reader) {
		head, _ := headBytes(br)
		heads <- strings.ToLower(string(head))
		_, _ = fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nTransfer-Encoding: gzip, chunked\r\n\r\n%x\r\n%s\r\n0\r\n\r\n", z.Len(), z.Bytes())
	})
	gw, _, _, _ := gatewayTo(t, a, origin, ModeTLS)
	c := tlsVia(t, gw, "api.github.com", ca)
	_, _ = io.WriteString(c, "GET / HTTP/1.1\r\nHost: api.github.com\r\nTE: gzip\r\nAccept-Encoding: gzip\r\nConnection: TE\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	if body, _ := io.ReadAll(resp.Body); resp.StatusCode != 502 || resp.Header.Get("X-Silo-Filter") != "bad_answer" || bytes.Contains(body, z.Bytes()) {
		t.Fatalf("%d %q %q", resp.StatusCode, resp.Header, body)
	}
	if head := <-heads; strings.Contains(head, "\nte:") || strings.Contains(head, "accept-encoding") {
		t.Fatalf("the origin was asked for a coding:\n%s", head)
	}
}

// A plain client may close its side once it has asked, and still wants its
// answer (nc, and some old HTTP libraries).
func TestAHalfClosedClientGetsItsAnswer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = headBytes(bufio.NewReader(c))
		time.Sleep(300 * time.Millisecond)
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
	}()
	gw, _, _, _ := gatewayTo(t, testApply(t), ln.Addr().String(), ModeHTTP)
	c := dialProxy(t, gw)
	_, _ = io.WriteString(c, getRoot)
	_ = c.(*net.TCPConn).CloseWrite()
	readOK(t, bufio.NewReader(c))
}
