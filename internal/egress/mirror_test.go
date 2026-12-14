package egress

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
	v1 "silo.agent/gen/silo/v1"
)

// gatewayTo is a gateway door in mode whose every origin dial goes to addr,
// counting the dials.
func gatewayTo(t *testing.T, a *v1.EgressApply, addr, mode string) (string, *CA, *eventLog, *atomic.Int32) {
	t.Helper()
	s, err := NewState(a)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := LoadCA(a.CaCert, a.CaKey)
	if err != nil {
		t.Fatal(err)
	}
	b1 := s.Client(netip.MustParseAddr("10.213.1.1"))
	g := NewGuard(s, nil, nil)
	g.Resolve = noResolve
	log := &eventLog{}
	dials := &atomic.Int32{}
	p := &Proxy{
		Client: func(_, _ netip.Addr) *Client { return b1 },
		Guard:  func() *Guard { return g },
		Dial: func(context.Context, string, string) (net.Conn, error) {
			dials.Add(1)
			return net.Dial("tcp", addr)
		},
		Roots:  ca.Pool(),
		report: log.report,
	}
	return serveProxy(t, p, mode), ca, log, dials
}

// keptOrigin is a TLS origin that serves any number of requests on a
// connection, handing back each request's head as it came over the wire.
func keptOrigin(t *testing.T, ca *CA) (net.Listener, *atomic.Int32, <-chan string) {
	t.Helper()
	cfg := &tls.Config{GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
		return ca.Cert(h.ServerName, time.Now())
	}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	accepts := &atomic.Int32{}
	heads := make(chan string, 16)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepts.Add(1)
			go func() {
				tc := tls.Server(c, cfg)
				defer tc.Close()
				serveHeads(tc, heads)
			}()
		}
	}()
	return ln, accepts, heads
}

// serveHeads answers every request on c with "ok", sending its head on.
func serveHeads(c net.Conn, heads chan<- string) {
	br := bufio.NewReader(c)
	for {
		head, err := headBytes(br)
		if err != nil {
			return
		}
		req, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(head)))
		if err != nil {
			return
		}
		if req.ContentLength > 0 {
			_, _ = io.CopyN(io.Discard, br, req.ContentLength)
		}
		heads <- string(head)
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
	}
}

// headBytes reads one request's head, exactly as it came.
func headBytes(br *bufio.Reader) ([]byte, error) {
	var head []byte
	for !bytes.HasSuffix(head, []byte("\r\n\r\n")) {
		b, err := br.ReadByte()
		if err != nil {
			return nil, err
		}
		head = append(head, b)
	}
	return head, nil
}

func readOK(t *testing.T, br *bufio.Reader) {
	t.Helper()
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(body) != "ok" {
		t.Fatalf("status %d body %q", resp.StatusCode, body)
	}
}

// A box's kept-alive connection is one connection to the origin, kept alive
// too: no handshake per request, as the box itself would have made none.
func TestKeepAliveKeepsOneOriginConnection(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	origin, accepts, heads := keptOrigin(t, ca)
	gw, _, _, dials := gatewayTo(t, a, origin.Addr().String(), ModeTLS)
	tc := tlsVia(t, gw, "origin.test", ca)
	br := bufio.NewReader(tc)
	for i := range 4 {
		_, _ = fmt.Fprintf(tc, "GET /%d HTTP/1.1\r\nHost: origin.test\r\n\r\n", i)
		readOK(t, br)
		<-heads
	}
	if d, n := dials.Load(), accepts.Load(); d != 1 || n != 1 {
		t.Fatalf("%d dials and %d origin connections for four requests on one, want 1", d, n)
	}
}

// What reaches the origin is the box's own request: its header lines in its
// order and case, spacing and repeats kept, nothing added in its name (Go's
// writer would sort them, canonicalise them and add a User-Agent).
func TestHTTP1RequestGoesOutAsTheBoxWroteIt(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	origin, _, heads := keptOrigin(t, ca)
	gw, _, _, _ := gatewayTo(t, a, origin.Addr().String(), ModeTLS)
	tc := tlsVia(t, gw, "origin.test", ca)
	sent := "GET /p?q=1 HTTP/1.1\r\nhost: origin.test\r\nx-Zeta: 1\r\nAccept:  */*\r\nx-alpha: 2\r\nCookie: a=1\r\nCookie: b=2\r\n\r\n"
	_, _ = io.WriteString(tc, sent)
	readOK(t, bufio.NewReader(tc))
	if got := <-heads; got != sent {
		t.Fatalf("the origin got\n%q\nwant the box's own\n%q", got, sent)
	}

	// A Host naming another site on the same connection is the verdict's
	// host again, in the line's own place.
	tc2 := tlsVia(t, gw, "origin.test", ca)
	_, _ = io.WriteString(tc2, "GET / HTTP/1.1\r\nX-First: 1\r\nHost: fronted.example\r\n\r\n")
	readOK(t, bufio.NewReader(tc2))
	if got := <-heads; got != "GET / HTTP/1.1\r\nX-First: 1\r\nHost: origin.test\r\n\r\n" {
		t.Fatalf("a fronted Host went out as %q", got)
	}
}

// Through the proxy door an absolute URI becomes the origin's own form, the
// proxy's own headers go, and the rest is the client's.
func TestProxyDoorRequestKeepsTheClientsHeaders(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	heads := make(chan string, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); serveHeads(c, heads) }()
		}
	}()
	gw, _, _, _ := gatewayTo(t, testApply(t), ln.Addr().String(), ModeProxy)
	conn := dialProxy(t, gw)
	_, _ = io.WriteString(conn, "GET http://origin.test/x HTTP/1.1\r\nHost: origin.test\r\nProxy-Connection: keep-alive\r\nUser-Agent: curl/8.11\r\nAccept: */*\r\n\r\n")
	readOK(t, bufio.NewReader(conn))
	if got := <-heads; got != "GET /x HTTP/1.1\r\nHost: origin.test\r\nUser-Agent: curl/8.11\r\nAccept: */*\r\n\r\n" {
		t.Fatalf("the origin got %q", got)
	}
}

// An origin that closes the connection closes the box's with it, as it would
// have closed the box's own.
func TestOriginClosingClosesTheBoxConnection(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	origin, _ := originServe(t, ca, func(_ *http.Request, _ []byte, w io.Writer) {
		_, _ = io.WriteString(w, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
	})
	gw, _, _, _ := gatewayTo(t, a, origin.Addr().String(), ModeTLS)
	tc := tlsVia(t, gw, "origin.test", ca)
	br := bufio.NewReader(tc)
	_, _ = io.WriteString(tc, "GET / HTTP/1.1\r\nHost: origin.test\r\n\r\n")
	readOK(t, br)
	_ = tc.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := br.ReadByte(); err != io.EOF {
		t.Fatalf("the box connection stayed open after the origin closed: %v", err)
	}
}

// Through the proxy door, a request to an origin that closed its kept-alive
// connection is sent again on a new one.
func TestProxyDoorRedialsAClosedOrigin(t *testing.T) {
	origin := originRaw(t, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
	gw, _, _, dials := gatewayTo(t, testApply(t), origin.Addr().String(), ModeProxy)
	conn := dialProxy(t, gw)
	br := bufio.NewReader(conn)
	for i := range 3 {
		_, _ = fmt.Fprintf(conn, "GET http://origin.test/%d HTTP/1.1\r\nHost: origin.test\r\n\r\n", i)
		readOK(t, br)
	}
	if d := dials.Load(); d != 3 {
		t.Fatalf("%d dials, want one per request to an origin that closes each time", d)
	}
}

// A box that resumes its TLS session with the gateway resumes the gateway's
// with the origin, from that client's own session cache.
func TestTLSSessionResumesWithTheOrigin(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	cfg := &tls.Config{GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
		return ca.Cert(h.ServerName, time.Now())
	}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	resumed := make(chan bool, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				tc := tls.Server(c, cfg)
				defer tc.Close()
				if tc.Handshake() != nil {
					return
				}
				resumed <- tc.ConnectionState().DidResume
				serveHeads(tc, make(chan string, 8))
			}()
		}
	}()
	gw, _, _, _ := gatewayTo(t, a, ln.Addr().String(), ModeTLS)
	cache := tls.NewLRUClientSessionCache(4)
	for i := range 2 {
		raw, err := net.Dial("tcp", gw)
		if err != nil {
			t.Fatal(err)
		}
		_ = raw.SetDeadline(time.Now().Add(5 * time.Second))
		tc := tls.Client(raw, &tls.Config{ServerName: "origin.test", RootCAs: ca.Pool(), ClientSessionCache: cache})
		_, _ = io.WriteString(tc, "GET / HTTP/1.1\r\nHost: origin.test\r\nConnection: close\r\n\r\n")
		readOK(t, bufio.NewReader(tc))
		tc.Close()
		if got := <-resumed; got != (i == 1) {
			t.Fatalf("connection %d resumed with the origin: %v", i, got)
		}
	}
	// A client with no ticket of its own (no pre-shared key in its hello, but
	// the session-ticket extension, as Python's) makes a full handshake,
	// though the cache holds the origin's ticket: utls panicked here, and
	// the panic took the gateway down.
	raw, err := net.Dial("tcp", gw)
	if err != nil {
		t.Fatal(err)
	}
	_ = raw.SetDeadline(time.Now().Add(5 * time.Second))
	tc := tls.Client(raw, &tls.Config{ServerName: "origin.test", RootCAs: ca.Pool(), ClientSessionCache: tls.NewLRUClientSessionCache(1)})
	_, _ = io.WriteString(tc, "GET / HTTP/1.1\r\nHost: origin.test\r\nConnection: close\r\n\r\n")
	readOK(t, bufio.NewReader(tc))
	tc.Close()
	if <-resumed {
		t.Fatal("a hello with no pre-shared key resumed with the origin")
	}
}

// A box that offers to resume its session with the gateway sends a
// pre-shared key (from its second connection on, its cache holding the
// gateway's ticket), but the gateway may hold no ticket of the origin's to put
// in its place (an origin that issues none, a ticket spent or dropped from the
// cache, another host than the one the box's ticket came from). The origin is then dialed
// with a full handshake: utls refused it as an "empty psk", and Chromium's
// every resumed connection to such a site failed (x.com after its first page).
func TestResumingBoxReachesAnOriginWithNoTicket(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	cfg := &tls.Config{SessionTicketsDisabled: true, GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
		return ca.Cert(h.ServerName, time.Now())
	}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				tc := tls.Server(c, cfg)
				defer tc.Close()
				if tc.Handshake() != nil {
					return
				}
				serveHeads(tc, make(chan string, 8))
			}()
		}
	}()
	gw, _, _, _ := gatewayTo(t, a, ln.Addr().String(), ModeTLS)
	cache := tls.NewLRUClientSessionCache(4)
	for range 3 {
		raw, err := net.Dial("tcp", gw)
		if err != nil {
			t.Fatal(err)
		}
		_ = raw.SetDeadline(time.Now().Add(5 * time.Second))
		tc := tls.Client(raw, &tls.Config{ServerName: "origin.test", RootCAs: ca.Pool(), ClientSessionCache: cache})
		_, _ = io.WriteString(tc, "GET / HTTP/1.1\r\nHost: origin.test\r\nConnection: close\r\n\r\n")
		readOK(t, bufio.NewReader(tc))
		tc.Close()
	}
}

// chromeSettings are a Chrome's SETTINGS, in its order.
var chromeSettings = []http2.Setting{
	{ID: http2.SettingHeaderTableSize, Val: 65536},
	{ID: http2.SettingEnablePush, Val: 0},
	{ID: http2.SettingInitialWindowSize, Val: 6291456},
	{ID: http2.SettingMaxHeaderListSize, Val: 262144},
}

// h2Seen is what a raw HTTP/2 origin saw of a connection.
type h2Seen struct {
	settings []http2.Setting
	window   uint32
	streams  []h2Req
}

type h2Req struct {
	id     uint32
	fields []hpack.HeaderField
	prio   http2.PriorityParam
}

// rawH2Origin is an HTTP/2 origin that records the frames a connection opens
// with and each request's fields, answering each with "hello".
func rawH2Origin(t *testing.T, ca *CA, want int) (net.Listener, <-chan h2Seen) {
	t.Helper()
	cfg := &tls.Config{NextProtos: []string{"h2"}, GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
		return ca.Cert(h.ServerName, time.Now())
	}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	seen := make(chan h2Seen, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		tc := tls.Server(c, cfg)
		defer tc.Close()
		pre := make([]byte, len(http2.ClientPreface))
		if _, err := io.ReadFull(tc, pre); err != nil {
			return
		}
		fr := http2.NewFramer(tc, tc)
		fr.ReadMetaHeaders = hpack.NewDecoder(65536, nil)
		_ = fr.WriteSettings()
		var s h2Seen
		var enc bytes.Buffer
		he := hpack.NewEncoder(&enc)
		for len(s.streams) < want {
			f, err := fr.ReadFrame()
			if err != nil {
				return
			}
			switch f := f.(type) {
			case *http2.SettingsFrame:
				if !f.IsAck() && s.settings == nil {
					_ = f.ForeachSetting(func(st http2.Setting) error { s.settings = append(s.settings, st); return nil })
					_ = fr.WriteSettingsAck()
				}
			case *http2.WindowUpdateFrame:
				if f.StreamID == 0 && s.window == 0 && len(s.streams) == 0 {
					s.window = f.Increment
				}
			case *http2.MetaHeadersFrame:
				s.streams = append(s.streams, h2Req{id: f.StreamID, fields: append([]hpack.HeaderField(nil), f.Fields...), prio: f.Priority})
				enc.Reset()
				_ = he.WriteField(hpack.HeaderField{Name: ":status", Value: "200"})
				_ = he.WriteField(hpack.HeaderField{Name: "alt-svc", Value: `h3=":443"`})
				_ = fr.WriteHeaders(http2.HeadersFrameParam{StreamID: f.StreamID, BlockFragment: enc.Bytes(), EndHeaders: true})
				_ = fr.WriteData(f.StreamID, true, []byte("hello"))
			}
		}
		seen <- s
		_, _ = io.Copy(io.Discard, tc)
	}()
	return ln, seen
}

// h2Box is a raw HTTP/2 client through the gateway at gw.
type h2Box struct {
	t   *testing.T
	fr  *http2.Framer
	enc *hpack.Encoder
	buf bytes.Buffer
}

func dialH2Box(t *testing.T, gw, host string, ca *CA) *h2Box {
	t.Helper()
	raw, err := net.Dial("tcp", gw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	tc := tls.Client(raw, &tls.Config{ServerName: host, RootCAs: ca.Pool(), NextProtos: []string{"h2", "http/1.1"}})
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	if p := tc.ConnectionState().NegotiatedProtocol; p != "h2" {
		t.Fatalf("the gateway offered %q, want the origin's h2", p)
	}
	_, _ = io.WriteString(tc, http2.ClientPreface)
	b := &h2Box{t: t, fr: http2.NewFramer(tc, tc)}
	b.fr.ReadMetaHeaders = hpack.NewDecoder(4096, nil)
	b.enc = hpack.NewEncoder(&b.buf)
	return b
}

func (b *h2Box) request(id uint32, fields []hpack.HeaderField, prio http2.PriorityParam) {
	b.buf.Reset()
	for _, f := range fields {
		_ = b.enc.WriteField(f)
	}
	if err := b.fr.WriteHeaders(http2.HeadersFrameParam{StreamID: id, BlockFragment: b.buf.Bytes(), EndStream: true, EndHeaders: true, Priority: prio}); err != nil {
		b.t.Fatal(err)
	}
}

// answer reads frames until stream id ends, answering its status, headers
// and body.
func (b *h2Box) answer(id uint32) (string, []hpack.HeaderField, string) {
	b.t.Helper()
	var status string
	var fields []hpack.HeaderField
	var body []byte
	for {
		f, err := b.fr.ReadFrame()
		if err != nil {
			b.t.Fatalf("stream %d: %v", id, err)
		}
		switch f := f.(type) {
		case *http2.MetaHeadersFrame:
			if f.StreamID == id {
				status = f.PseudoValue("status")
				fields = append([]hpack.HeaderField(nil), f.Fields...)
				if f.StreamEnded() {
					return status, fields, string(body)
				}
			}
		case *http2.DataFrame:
			if f.StreamID == id {
				body = append(body, f.Data()...)
				if f.StreamEnded() {
					return status, fields, string(body)
				}
			}
		case *http2.RSTStreamFrame:
			if f.StreamID == id {
				b.t.Fatalf("stream %d reset: %v", id, f.ErrCode)
			}
		}
	}
}

// Over HTTP/2 the origin sees the box's own connection: its SETTINGS in its
// order, its connection window, its stream ids, its priorities and its header
// fields in their order. What the gateway answers itself on a stream (a name
// the connection is not for) stays on that stream.
func TestH2CopiesTheClientsFrames(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	origin, seen := rawH2Origin(t, ca, 2)
	gw, _, _, _ := gatewayTo(t, a, origin.Addr().String(), ModeTLS)
	box := dialH2Box(t, gw, "origin.test", ca)
	if err := box.fr.WriteSettings(chromeSettings...); err != nil {
		t.Fatal(err)
	}
	if err := box.fr.WriteWindowUpdate(0, 15663105); err != nil {
		t.Fatal(err)
	}
	prio := http2.PriorityParam{StreamDep: 0, Exclusive: true, Weight: 255}
	first := []hpack.HeaderField{
		{Name: ":method", Value: "GET"}, {Name: ":authority", Value: "origin.test"},
		{Name: ":scheme", Value: "https"}, {Name: ":path", Value: "/a"},
		{Name: "sec-ch-ua", Value: `"Chromium";v="145"`}, {Name: "user-agent", Value: "Mozilla/5.0 test"},
		{Name: "accept", Value: "*/*"}, {Name: "zeta", Value: "1"}, {Name: "alpha", Value: "2"},
		{Name: "cookie", Value: "a=1"}, {Name: "cookie", Value: "b=2"},
	}
	box.request(1, first, prio)
	status, fields, body := box.answer(1)
	if status != "200" || body != "hello" {
		t.Fatalf("stream 1: %s %q", status, body)
	}
	for _, f := range fields {
		if f.Name == "alt-svc" {
			t.Fatal("Alt-Svc reached the box")
		}
	}
	box.request(3, []hpack.HeaderField{
		{Name: ":method", Value: "GET"}, {Name: ":authority", Value: "elsewhere.example"},
		{Name: ":scheme", Value: "https"}, {Name: ":path", Value: "/"},
	}, prio)
	if status, fields, _ := box.answer(3); status != "421" || !hasField(fields, "x-silo-filter", "misdirected") {
		t.Fatalf("another name on the connection: %s %v", status, fields)
	}
	second := []hpack.HeaderField{
		{Name: ":method", Value: "GET"}, {Name: ":scheme", Value: "https"},
		{Name: ":authority", Value: "origin.test"}, {Name: ":path", Value: "/b"},
		{Name: "accept", Value: "text/html"},
	}
	box.request(5, second, http2.PriorityParam{StreamDep: 0, Exclusive: true, Weight: 219})
	if status, _, body := box.answer(5); status != "200" || body != "hello" {
		t.Fatalf("stream 5: %s %q", status, body)
	}
	var s h2Seen
	select {
	case s = <-seen:
	case <-time.After(5 * time.Second):
		t.Fatal("the origin did not see both requests")
	}
	if !reflect.DeepEqual(s.settings, chromeSettings) {
		t.Errorf("SETTINGS = %v, want the box's %v", s.settings, chromeSettings)
	}
	if s.window != 15663105 {
		t.Errorf("connection window update = %d, want the box's 15663105", s.window)
	}
	if len(s.streams) != 2 || s.streams[0].id != 1 || s.streams[1].id != 5 {
		t.Fatalf("streams = %+v, want the box's ids 1 and 5", s.streams)
	}
	if !reflect.DeepEqual(s.streams[0].fields, first) || !reflect.DeepEqual(s.streams[1].fields, second) {
		t.Errorf("fields =\n%v\n%v\nwant the box's own", s.streams[0].fields, s.streams[1].fields)
	}
	if s.streams[0].prio != prio || s.streams[1].prio.Weight != 219 {
		t.Errorf("priorities = %+v, %+v", s.streams[0].prio, s.streams[1].prio)
	}
}

func hasField(fields []hpack.HeaderField, name, value string) bool {
	for _, f := range fields {
		if f.Name == name && f.Value == value {
			return true
		}
	}
	return false
}

// h2Origin is a net/http HTTP/2 origin certified by ca, counting connections.
func h2Origin(t *testing.T, ca *CA, h http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.EnableHTTP2 = true
	srv.TLS = &tls.Config{GetCertificate: func(hi *tls.ClientHelloInfo) (*tls.Certificate, error) {
		return ca.Cert(hi.ServerName, time.Now())
	}}
	conns := &atomic.Int32{}
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			conns.Add(1)
		}
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, conns
}

// h2Client is Go's HTTP/2 client with every connection made to the gateway,
// counting them.
func h2Client(gw string, ca *CA) (*http.Client, *atomic.Int32) {
	dials := &atomic.Int32{}
	return &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{
		TLSClientConfig:   &tls.Config{RootCAs: ca.Pool()},
		ForceAttemptHTTP2: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			dials.Add(1)
			return (&net.Dialer{}).DialContext(ctx, "tcp", gw)
		},
	}}, dials
}

// Requests in parallel on one HTTP/2 connection, bodies past every window and
// past what the verdict reads, a surrogate swapped on the way out and back:
// all over one origin connection.
func TestH2RelaysAClientsTraffic(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	srv, conns := h2Origin(t, ca, func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			http.Error(w, "not h2", 500)
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Echo", r.Header.Get("Authorization"))
		w.Header().Set("X-Encoding", r.Header.Get("Accept-Encoding"))
		fmt.Fprintf(w, "%s %d %s", r.URL.Path, len(body), r.Header.Get("Authorization"))
	})
	gw, _, _, _ := gatewayTo(t, a, srv.Listener.Addr().String(), ModeTLS)
	client, boxDials := h2Client(gw, ca)
	// One request first, so the rest find the connection made: Go's client
	// dials once per request until one is.
	if resp, err := client.Get("https://origin.test/warm"); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}

	big := strings.Repeat("x", 3<<20)
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var body io.Reader
			method, want := "GET", fmt.Sprintf("/%d 0 ", i)
			if i%2 == 1 {
				method, body, want = "POST", strings.NewReader(big), fmt.Sprintf("/%d %d ", i, len(big))
			}
			req, _ := http.NewRequest(method, fmt.Sprintf("https://origin.test/%d", i), body)
			resp, err := client.Do(req)
			if err != nil {
				errs <- err
				return
			}
			got, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.ProtoMajor != 2 || string(got) != want {
				errs <- fmt.Errorf("request %d: HTTP/%d %q, want %q", i, resp.ProtoMajor, got, want)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if n, b := conns.Load(), boxDials.Load(); n != 1 || b != 1 {
		t.Errorf("%d origin connections for %d of the box's, want one each", n, b)
	}

	req, _ := http.NewRequest("GET", "https://api.github.com/user", nil)
	req.Header.Set("Authorization", "Bearer ghp_SURROGATE0000000000")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(got) != "/user 0 Bearer ghp_SURROGATE0000000000" || resp.Header.Get("X-Echo") != "Bearer ghp_SURROGATE0000000000" {
		t.Fatalf("the box saw %q / %q: the real value came back, or the stand-in went out", got, resp.Header.Get("X-Echo"))
	}
	if resp.Header.Get("X-Encoding") != "" {
		t.Fatalf("the origin was asked for %q where its answer is read", resp.Header.Get("X-Encoding"))
	}
}

// A request the filter refuses is answered on its own stream, in words, and
// the connection goes on serving the others.
func TestH2BlockIsAnsweredInItsStream(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	srv, _ := h2Origin(t, ca, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "fine")
	})
	gw, _, log, _ := gatewayTo(t, a, srv.Listener.Addr().String(), ModeTLS)
	client, _ := h2Client(gw, ca)
	req, _ := http.NewRequest("GET", "https://upload.example/", nil)
	req.Header.Set("Authorization", "Bearer ghp_SURROGATE0000000000")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || resp.Header.Get("X-Silo-Filter") != "surrogate_leak" || !strings.Contains(string(body), "Silo network filter") {
		t.Fatalf("leak answered %d %q %q", resp.StatusCode, resp.Header.Get("X-Silo-Filter"), body)
	}
	if !log.has("surrogate_leak upload.example") {
		t.Fatalf("not reported: %v", log.got)
	}
	resp, err = client.Get("https://upload.example/ok")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "fine" || resp.ProtoMajor != 2 {
		t.Fatalf("after a block: HTTP/%d %d %q", resp.ProtoMajor, resp.StatusCode, body)
	}
}

// A surrogate deep in an HTTP/2 upload, past what the verdict reads, ends the
// stream before it reaches a host it is not for.
func TestH2StopsALeakPastThePayloadCap(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	got := make(chan string, 1)
	srv, _ := h2Origin(t, ca, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- string(b)
	})
	gw, _, log, _ := gatewayTo(t, a, srv.Listener.Addr().String(), ModeTLS)
	client, _ := h2Client(gw, ca)
	body := strings.Repeat("x", payloadCap+100) + "ghp_SURROGATE0000000000"
	resp, err := client.Post("https://upload.example/", "text/plain", strings.NewReader(body))
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("status %d", resp.StatusCode)
		}
	}
	if !log.has("surrogate_leak upload.example") {
		t.Fatalf("not reported: %v", log.got)
	}
	select {
	case b := <-got:
		if strings.Contains(b, "SURROGATE") {
			t.Fatal("the stand-in reached the origin")
		}
	case <-time.After(300 * time.Millisecond):
	}
}
