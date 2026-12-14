package egress

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/http2"
)

const (
	// payloadCap bounds what the shape checks read of one request. The rest
	// of a body streams on, read only for surrogates.
	payloadCap = 256 << 10
	// headPeek is how much of a response is read to spot an executable.
	headPeek = 512
	// helloTimeout is how long a TLS hello and handshake may take: a box must
	// not hold the gateway's connections open by saying nothing.
	helloTimeout = 30 * time.Second
)

// Proxy is the HTTP door: an explicit HTTP proxy (absolute-URI and CONNECT), a
// transparent listener on 80, and a transparent MITM on 443. Every request is
// judged, surrogates are swapped, and the origin is reached the way the box
// would have reached it: its own TLS hello, its own protocol (HTTP/2 relayed
// frame by frame, see h2.go), its own header lines, one origin connection for
// each of its connections.
type Proxy struct {
	// Client finds who a connection belongs to from its two ends.
	Client func(remote, local netip.Addr) *Client
	Guard  func() *Guard
	// Slots share the connections out among the clients, so one Bot cannot
	// use up the gateway every other Bot goes through; nil admits all.
	Slots *slots
	// Dial opens a plain TCP connection to the origin; nil is the guarded
	// dial.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Roots verify the origins; nil is the system's.
	Roots *x509.CertPool
	// report records a block or a flag; Traffic sums every request (pass
	// included) into the per-minute rows.
	report  func(c *Client, host string, v Verdict, up, down int64)
	Traffic func(c *Client, host string, up, down int64, verdict string)

	cacheMu sync.Mutex
	caches  map[string]*tlsMemory
	issuers issuers
}

// verdictName is the traffic-row label for a verdict: block, flag, or "" for a
// pass.
func verdictName(v Verdict) string {
	switch {
	case v.Block:
		return "block"
	case v.Flag:
		return "flag"
	}
	return ""
}

func (p *Proxy) dial(ctx context.Context, g *Guard, c *Client, network, addr string) (net.Conn, error) {
	if p.Dial != nil {
		return p.Dial(ctx, network, addr)
	}
	return g.Dial(ctx, c, network, addr)
}

// Serve accepts connections until ctx ends, running each through one of the
// three doors.
func (p *Proxy) Serve(ctx context.Context, ln net.Listener, mode string) error {
	return serveConns(ctx.Done(), ln, "a connection", func(conn net.Conn) { _ = p.conn(ctx, conn, mode) })
}

// survive ends a goroutine that panicked with a line in the log instead of the
// whole gateway: a library meeting a hello or a frame it did not expect must
// cost that connection, not every Bot's network.
func survive(what string) {
	if v := recover(); v != nil {
		log.Printf("egress: %s ended in a panic: %v\n%s", what, v, debug.Stack())
	}
}

// Modes a listener runs in.
const (
	// ModeProxy is an explicit HTTP proxy (absolute-URI and CONNECT).
	ModeProxy = "proxy"
	// ModeHTTP is a transparent listener on 80: origin-form requests.
	ModeHTTP = "http"
	// ModeTLS is a transparent listener on 443: a raw TLS hello.
	ModeTLS = "tls"
)

func (p *Proxy) conn(ctx context.Context, conn net.Conn, mode string) error {
	c := p.Client(addrOf(conn.RemoteAddr()), addrOf(conn.LocalAddr()))
	if c == nil {
		// Not from a client network: the gateway's own ordinary network (any
		// container on it) or a stray route. DNS and SOCKS refuse these too;
		// the filter is nobody's open proxy.
		return nil
	}
	release, full := p.Slots.take(ctx, c)
	if release == nil {
		if mode != ModeTLS && !full {
			writeAnswer(conn, http.StatusServiceUnavailable, "busy", "Silo network filter: this Bot has too many connections open through the filter at once. Close some, or wait, and try again.")
			hangUp(conn, false, false)
		}
		return nil
	}
	defer release()
	ctx = withAsker(ctx, c)
	br := newWire(conn, 16<<10)
	if mode == ModeTLS {
		return p.transparentTLS(ctx, conn, br, c)
	}
	// A transparent listener only ever sees origin-form requests, but the
	// same loop handles a proxy's absolute-URI ones.
	return p.serveHTTP(ctx, &h1conn{client: conn, br: br, c: c})
}

// clientName names c in the gateway's log.
func clientName(c *Client) string {
	if c.Name != "" {
		return c.Name
	}
	return clientKey(c)
}

// failed answers the box for an origin that could not be reached or did not
// answer, logs it (the box sees only the answer) and counts it. A lookup
// error's own text names the nameserver from resolv.conf, which is not the one
// asked when the control plane named upstreams (see Resolver), so the log
// carries the classified sentence, not the raw error.
func (p *Proxy) failed(client io.Writer, c *Client, host string, port int, stage string, err error) {
	writeFailure(client, p.failure(c, host, port, stage, err))
}

// failure is failed without the answer.
func (p *Proxy) failure(c *Client, host string, port int, stage string, err error) failure {
	f := upstreamFailure(stage, host, port, err)
	log.Printf("egress: %s %s:%d: %s (%s)", stage, host, port, f.text, f.reason)
	if f.block {
		p.reportVerdict(c, host, Verdict{Block: true, Reason: f.reason, Detail: f.text}, 0, 0)
		p.traffic(c, host, 0, 0, "block")
	} else {
		p.traffic(c, host, 0, 0, "")
	}
	return f
}

// handleConnect answers a proxy CONNECT: a plain TLS splice for a pass-through
// host, a MITM otherwise.
func (p *Proxy) handleConnect(ctx context.Context, client net.Conn, br *wire, c *Client, authority string) (bool, error) {
	host, port := hostPort(authority, 443)
	if host == "" {
		writeBlock(client, "bad_request", "The CONNECT names no host.")
		return true, nil
	}
	g := p.Guard()
	if g.State.passThrough(c, host) {
		if v := p.passVerdict(ctx, g, c, host, port); v.Block {
			writeBlock(client, v.Reason, v.Detail)
			return true, nil
		}
		up, err := p.dial(ctx, g, c, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			p.failed(client, c, host, port, stageDial, err)
			return true, nil
		}
		defer up.Close()
		if _, err := io.WriteString(client, connectOK); err != nil {
			return true, err
		}
		p.passed(c, host, br, client, up)
		return true, nil
	}
	if _, err := io.WriteString(client, connectOK); err != nil {
		return true, err
	}
	// A TLS hello follows for https and wss: decrypt both sides. A browser
	// also tunnels plain ws:// (and http:// on some setups) through CONNECT,
	// and that is served as the plain HTTP door does, the tunnel's port the
	// default for a Host header that names none.
	_ = client.SetReadDeadline(time.Now().Add(helloTimeout))
	first, err := br.Peek(1)
	_ = client.SetReadDeadline(time.Time{})
	if err != nil {
		return true, nil
	}
	if first[0] != recordHandshake {
		return true, p.serveHTTP(ctx, &h1conn{client: client, br: br, c: c, defPort: port})
	}
	return true, p.mitm(ctx, client, br, nil, c, host, port)
}

const connectOK = "HTTP/1.1 200 Connection Established\r\n\r\n"

// passed splices a tunnel nothing of which is read, and counts it.
func (p *Proxy) passed(c *Client, host string, src io.Reader, client, up net.Conn) {
	sent, down := splice(src, client, up)
	p.traffic(c, host, sent, down, "")
}

// transparentTLS handles a raw TLS connection on 443: it reads the hello to
// learn the host, then splices or MITMs.
func (p *Proxy) transparentTLS(ctx context.Context, conn net.Conn, br *wire, c *Client) error {
	_ = conn.SetReadDeadline(time.Now().Add(helloTimeout))
	raw, sni, err := readClientHello(br)
	if err != nil {
		return err
	}
	_ = conn.SetReadDeadline(time.Time{})
	host := NormHost(sni)
	if host == "" {
		return errors.New("no SNI in the hello")
	}
	if p.Guard().State.passThrough(c, host) {
		return p.passTLS(ctx, conn, br, raw, c, host, 443)
	}
	return p.mitm(ctx, conn, br, raw, c, host, 443)
}

// passTLS splices a TLS connection whose hello was read already.
func (p *Proxy) passTLS(ctx context.Context, conn net.Conn, br *wire, raw []byte, c *Client, host string, port int) error {
	g := p.Guard()
	if v := p.passVerdict(ctx, g, c, host, port); v.Block {
		// No TLS to answer in: the box sees the connection end.
		return nil
	}
	up, err := p.dial(ctx, g, c, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		f := upstreamFailure(stageDial, host, port, err)
		log.Printf("egress: dial %s:%d: %s (%s)", host, port, f.text, f.reason)
		return err
	}
	defer up.Close()
	p.passed(c, host, clientReader(br, raw), conn, up)
	return nil
}

// mitm decrypts the client and serves its requests to host. raw is the hello
// when it was already read off br.
func (p *Proxy) mitm(ctx context.Context, client net.Conn, br *wire, raw []byte, c *Client, host string, port int) error {
	if raw == nil {
		_ = client.SetReadDeadline(time.Now().Add(helloTimeout))
		r, sni, err := readClientHello(br)
		if err != nil {
			return err
		}
		_ = client.SetReadDeadline(time.Time{})
		raw = r
		if hello := NormHost(sni); hello != "" {
			host = hello
		}
	}
	g := p.Guard()
	if g.State == nil || g.State.ca == nil {
		// The CA went away under this connection: splice, judged as one.
		return p.passTLS(ctx, client, br, raw, c, host, port)
	}
	// The origin is reached before the box's handshake is answered, with the
	// box's own hello: the box is then offered exactly the protocol the
	// origin chose from its list, and speaks it to the gateway as it would
	// have to the origin. A host the lists refuse is not reached at all, and
	// one that cannot be reached is told to the box in words once it asks.
	//
	// A box that leaves meanwhile, as a browser does with a connection it
	// opened ahead of need, ends the try.
	h := &h1conn{c: c, tlsHost: host, defPort: port, hello: raw}
	dctx, left := context.WithCancel(ctx)
	defer left()
	waiting := keepVigil(client, br.Reader, func(err error) {
		if err != errSpoke {
			left()
		}
	})
	if hv := g.CheckHost(dctx, c, host, port, "https"); !hv.Block {
		h.up, h.failStage, h.failErr = p.dialOrigin(dctx, g, c, host, port, true, raw, "")
		h.failAt = time.Now()
	}
	if err := waiting.stop(); err != errSpoke && !isDeadline(err) {
		h.closeUp()
		return err
	}
	proto := ""
	if h.up != nil {
		proto = h.up.proto
	}
	if alpn := alpnFromClientHello(helloBody(raw)); h.up == nil && len(alpn) > 0 && !slices.Contains(alpn, "http/1.1") && slices.Contains(alpn, "h2") {
		// A client that speaks nothing but HTTP/2 is told in HTTP/2.
		proto = "h2"
	}
	tlsConn := tls.Server(&prefixConn{Conn: client, r: clientReader(br, raw)}, serverTLSConfig(g.State.ca, proto, host))
	hctx, cancel := context.WithTimeout(ctx, helloTimeout)
	err := tlsConn.HandshakeContext(hctx)
	cancel()
	if err != nil {
		h.closeUp()
		// The box refused the gateway's certificate (a stale CA after a
		// rotation, a client with its own trust store): say so, because the
		// box only sees a broken connection. A connection closed before the
		// handshake ends is a browser dropping a socket it opened ahead of
		// need, which is nothing to report.
		if !errors.Is(err, io.EOF) && !errors.Is(err, syscall.ECONNRESET) && !errors.Is(err, syscall.EPIPE) {
			log.Printf("egress: tls from a client for %s: %v (a program that keeps its own list of authorities, or a machine made before the filter's certificate changed, does not trust it)", host, err)
		}
		return err
	}
	h.client, h.br = tlsConn, newWire(tlsConn, 16<<10)
	if tlsConn.ConnectionState().NegotiatedProtocol == "h2" {
		if h.up == nil {
			return p.refuseH2(ctx, tlsConn, h)
		}
		up := h.up
		h.up = nil
		return p.relayH2(ctx, tlsConn, up, c, host, port)
	}
	if h.up != nil && h.up.proto == "h2" {
		// Cannot happen with the box's own list, but an origin speaking
		// HTTP/2 to a box speaking HTTP/1.1 cannot be relayed: the next
		// request makes an HTTP/1.1 connection.
		h.closeUp()
	}
	return p.serveHTTP(ctx, h)
}

// refuseH2 answers every request of a box that speaks only HTTP/2 with why its
// origin has no connection: the host is refused, or could not be reached.
func (p *Proxy) refuseH2(ctx context.Context, client net.Conn, h *h1conn) error {
	(&http2.Server{IdleTimeout: failedFor}).ServeConn(client, &http2.ServeConnOpts{Context: ctx, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer survive("a refusal")
		code, reason, text := http.StatusForbidden, "", ""
		if v := p.Guard().CheckHost(ctx, h.c, h.tlsHost, h.defPort, "https"); v.Block || h.failErr == nil {
			p.reportVerdict(h.c, h.tlsHost, v, 0, 0)
			p.traffic(h.c, h.tlsHost, 0, 0, "block")
			reason, text = v.Reason, blockText(v.Detail)
		} else {
			f := p.failure(h.c, h.tlsHost, h.defPort, h.failStage, h.failErr)
			code, reason, text = f.status, f.reason, f.Text()
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Silo-Filter", reason)
		w.Header().Set("Connection", "close")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, text+"\n")
	})})
	return nil
}

// passVerdict judges a connection that will be spliced rather than decrypted:
// a host on the Pass-through list, or every host while no CA is loaded. Nothing
// inside it can be read, but the lists, the threat feeds and the
// internal-address check hold for it as for any request, so neither an owner's
// Pass entry nor a CA that failed to load turns the filter off. A spliced
// stream to a port other than 443 is a raw TCP tunnel, which only the
// Other-protocols switch opens.
func (p *Proxy) passVerdict(ctx context.Context, g *Guard, c *Client, host string, port int) Verdict {
	v := g.Check(ctx, Request{Client: c, Host: host, Port: port, Proto: "https"})
	if !v.Block && port != 443 && !g.State.OtherProtocols(c) {
		v = Verdict{Block: true, Reason: "other_protocols",
			Detail: fmt.Sprintf("port %d is not HTTPS here; the Bot's owner can turn on Other protocols", port)}
	}
	if v.Block || v.Flag {
		p.reportVerdict(c, host, v, 0, 0)
	}
	if v.Block {
		p.traffic(c, host, 0, 0, "block")
	}
	return v
}

func (p *Proxy) reportVerdict(c *Client, host string, v Verdict, up, down int64) {
	if p.report != nil {
		p.report(c, host, v, up, down)
	}
}

func (p *Proxy) traffic(c *Client, host string, up, down int64, verdict string) {
	if p.Traffic != nil {
		p.Traffic(c, host, up, down, verdict)
	}
}

// clientReader replays raw (an already-read hello) then reads from src.
func clientReader(src io.Reader, raw []byte) io.Reader {
	if raw == nil {
		return src
	}
	return io.MultiReader(bytes.NewReader(raw), src)
}

// prefixConn reads through r but writes and reports the address of the real
// connection (so tls.Server still sees a net.Conn).
type prefixConn struct {
	net.Conn
	r io.Reader
}

func (c *prefixConn) Read(b []byte) (int, error) { return c.r.Read(b) }

// NetConn is the connection underneath, as tls.Conn has it.
func (c *prefixConn) NetConn() net.Conn { return c.Conn }

// hostPort splits "host:port" (or a bare host) and applies a default port.
func hostPort(hostport string, def int) (string, int) {
	if hostport == "" {
		return "", def
	}
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return NormHost(hostport), def
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n > 65535 {
		return NormHost(host), def
	}
	return NormHost(host), n
}

// writeBlock answers a request the filter refused, with words the Box can act
// on. It never disguises itself as the origin. reason is the verdict's.
func writeBlock(w io.Writer, reason, detail string) {
	msg := blockText(detail)
	if reason == "" {
		reason = "blocked"
	}
	writeAnswer(w, http.StatusForbidden, reason, msg)
}

// writeAnswer is every answer the gateway makes itself, never the origin's:
// X-Silo-Filter carries a stable reason, so code can tell the filter speaking
// from a site that answered with the same status. It is never to be kept: the
// site may be back in a moment.
func writeAnswer(w io.Writer, code int, reason, msg string) {
	body := msg + "\n"
	fmt.Fprintf(w, "HTTP/1.1 %d %s\r\nContent-Type: text/plain; charset=utf-8\r\nCache-Control: no-store\r\nX-Silo-Filter: %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		code, http.StatusText(code), reason, len(body), body)
}
