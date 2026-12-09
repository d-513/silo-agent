package egress

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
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
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
	utls "github.com/refraction-networking/utls"
)

const (
	// payloadCap bounds what the shape checks read of one request. The rest
	// of a body streams on, read only for surrogates.
	payloadCap = 256 << 10
	// headPeek is how much of a response is read to spot an executable.
	headPeek = 512
	// idleTimeout is how long a connection may sit between requests, and
	// helloTimeout how long a TLS hello and handshake may take: a box must
	// not hold the gateway's connections open by saying nothing.
	idleTimeout  = 2 * time.Minute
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
	// Admit takes one of the client's connection slots; nil admits all. A
	// box past its share is refused, so one Bot cannot use up the gateway
	// every other Bot goes through.
	Admit func(c *Client) (release func(), ok bool)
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
	caches  map[string]utls.ClientSessionCache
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

func (p *Proxy) dial(ctx context.Context, g *Guard, network, addr string) (net.Conn, error) {
	if p.Dial != nil {
		return p.Dial(ctx, network, addr)
	}
	return g.Dial(ctx, network, addr)
}

// Serve accepts connections until ctx ends, running each through one of the
// three doors.
func (p *Proxy) Serve(ctx context.Context, ln net.Listener, mode string) error {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		go func() {
			defer conn.Close()
			defer survive("a connection")
			_ = p.conn(ctx, conn, mode)
		}()
	}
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
	if p.Admit != nil {
		release, ok := p.Admit(c)
		if !ok {
			if mode != ModeTLS {
				writeAnswer(conn, http.StatusServiceUnavailable, "busy", "Silo network filter: this Bot has too many connections open through the filter at once. Close some, or wait, and try again.")
			}
			return nil
		}
		defer release()
	}
	if mode == ModeTLS {
		return p.transparentTLS(ctx, conn, c)
	}
	// A transparent listener only ever sees origin-form requests, but the
	// same loop handles a proxy's absolute-URI ones.
	return p.serveHTTP(ctx, &h1conn{client: conn, br: bufio.NewReader(conn), c: c})
}

// h1conn is one box connection served as HTTP/1.1, and the origin connection
// it keeps.
type h1conn struct {
	client net.Conn
	br     *bufio.Reader
	c      *Client
	// tlsHost, when set, is the decrypted origin every request goes to (a
	// MITM session), at defPort, reached with the box's hello. Otherwise each
	// request names its own host, defPort its default port when set.
	tlsHost string
	defPort int
	hello   []byte
	up      *originConn
	// failErr is why the MITM session's origin could not be reached when the
	// box connected (at failStage): every request is answered with it.
	failStage string
	failErr   error
}

// closeUp drops the origin connection.
func (h *h1conn) closeUp() {
	if h.up != nil {
		h.up.Close()
		h.up = nil
	}
}

// origin is the connection a request to host:port goes over: the one kept
// while it is that origin's and still open, else a new one. fresh skips the
// kept one (a request sent again after it was found closed).
func (h *h1conn) origin(ctx context.Context, p *Proxy, g *Guard, host string, port int, secure, fresh bool) (*originConn, string, error) {
	if h.up != nil {
		u := h.up
		if !fresh && u.host == host && u.port == port && u.secure == secure && u.resume() {
			return u, "", nil
		}
		h.closeUp()
	}
	if h.failErr != nil {
		return nil, h.failStage, h.failErr
	}
	hello, only := []byte(nil), ""
	if h.tlsHost != "" {
		// The box settled on HTTP/1.1 with the gateway: a later connection
		// asks the origin for that alone.
		hello, only = h.hello, "http/1.1"
	}
	u, stage, err := p.dialOrigin(ctx, g, h.c, host, port, secure, hello, only)
	if err != nil {
		return nil, stage, err
	}
	h.up = u
	return u, "", nil
}

// serveHTTP serves the box connection's requests one after another.
func (p *Proxy) serveHTTP(ctx context.Context, h *h1conn) error {
	defer h.closeUp()
	for {
		_ = h.client.SetReadDeadline(time.Now().Add(idleTimeout))
		rr, err := readRawRequest(h.br)
		if err != nil {
			if errors.Is(err, errHeadTooLarge) {
				writeAnswer(h.client, http.StatusRequestHeaderFieldsTooLarge, "bad_request", "Silo network filter: the request's headers are too large.")
			}
			return err
		}
		// A body may take as long as it takes; the slot cap bounds how many.
		_ = h.client.SetReadDeadline(time.Time{})
		done, err := p.handleRequest(ctx, h, rr)
		if err != nil || done {
			return err
		}
		if h.up != nil {
			// The origin closing the idle connection closes the box's too
			// when the two are one (a MITM session), as it would have closed
			// the box's own; elsewhere the next request makes another.
			var gone func()
			if h.tlsHost != "" {
				gone = func() { _ = h.client.Close() }
			}
			h.up.watch(gone)
		}
	}
}

// handleRequest judges and forwards one request. It reports whether the
// connection must end.
func (p *Proxy) handleRequest(ctx context.Context, h *h1conn, rr *rawRequest) (bool, error) {
	req := rr.req
	if req.Method == http.MethodConnect {
		if h.tlsHost != "" {
			writeBlock(h.client, "bad_request", "CONNECT inside a decrypted connection is not served.")
			return true, nil
		}
		return p.handleConnect(ctx, h.client, h.br, h.c, req)
	}
	host, port, secure := h.tlsHost, h.defPort, h.tlsHost != ""
	target := ""
	if !secure {
		switch {
		case req.URL.Host == "": // transparent, or plain inside a CONNECT: origin-form
			def := 80
			if h.defPort != 0 {
				def = h.defPort
			}
			host, port = hostPort(req.Host, def)
		case req.URL.Scheme == "https":
			// An absolute https URI (rare in a plain proxy): fetch it over TLS.
			host, port = hostPort(req.URL.Host, 443)
			secure = true
		default:
			host, port = hostPort(req.URL.Host, 80)
		}
		if req.URL.Host != "" {
			target = req.URL.RequestURI()
		}
	}
	if host == "" {
		writeBlock(h.client, "bad_request", "The request names no host.")
		return true, nil
	}
	return p.forward(ctx, h, rr, host, port, secure, target)
}

// forward sends one request on to host and its answer back. The body is never
// held whole: its first payloadCap bytes are read for the verdict, and the
// rest streams through the surrogate swaps, which end the upload if a stand-in
// turns up where it must not go. What goes out is the box's own request line
// and header lines, changed only where the gateway must (see outHead).
func (p *Proxy) forward(ctx context.Context, h *h1conn, rr *rawRequest, host string, port int, secure bool, target string) (bool, error) {
	client, c, req := h.client, h.c, rr.req
	expect := strings.EqualFold(req.Header.Get("Expect"), "100-continue")
	if expect {
		_, _ = io.WriteString(client, "HTTP/1.1 100 Continue\r\n\r\n")
	}
	var head []byte
	bodyDone := rr.body == nil
	if rr.body != nil {
		var err error
		head, err = io.ReadAll(io.LimitReader(rr.body, payloadCap))
		if err != nil {
			writeAnswer(client, http.StatusBadRequest, "bad_request", "Silo network filter: the request body could not be read; the client stopped sending it.")
			return true, nil
		}
		bodyDone = len(head) < payloadCap
	}
	g := p.Guard()
	proto := "http"
	if secure {
		proto = "https"
	}
	size := req.ContentLength
	if size < 0 {
		size = int64(len(head))
	}
	v := g.Check(ctx, Request{Client: c, Host: host, Port: port, Proto: proto, Method: req.Method,
		Path: req.URL.RequestURI(), Payload: payloadOf(req, head), Size: size, Secure: secure})
	if v.Block {
		p.reportVerdict(c, host, v, 0, 0)
		p.traffic(c, host, 0, 0, "block")
		writeBlock(client, v.Reason, v.Detail)
		return true, nil
	}
	if v.Flag {
		p.reportVerdict(c, host, v, size, 0)
	}
	b := g.State.bot(c)
	swapHost := secure && b.surrogateHost(host)
	hostValue := host
	if (secure && port != 443) || (!secure && port != 80) {
		hostValue = net.JoinHostPort(host, strconv.Itoa(port))
	}
	out := outHead{
		target: target,
		host:   hostValue,
		drop: func(name string) bool {
			switch name {
			case "proxy-connection", "proxy-authorization", "keep-alive":
				return true
			case "expect":
				return expect
			case "accept-encoding":
				// The answer is read for the real value, which a compressed
				// body would hide; ask for it plain.
				return swapHost
			}
			return false
		},
	}
	if swapHost {
		out.value = func(v string) string { return b.swapHeader(v, host) }
	}
	swaps := b.bodySwaps(host, secure)

	for attempt := 0; ; attempt++ {
		up, stage, err := h.origin(ctx, p, g, host, port, secure, attempt > 0)
		if err != nil {
			p.failed(client, c, host, port, stage, err)
			return true, nil
		}
		reused := up.used
		var rest io.Reader = bytes.NewReader(head)
		if !bodyDone {
			rest = io.MultiReader(rest, rr.body)
		}
		body := newReplacer(rest, swaps)
		sent := &countReader{r: body}
		if err := p.sendRequest(up, rr, out, sent, swaps); err != nil {
			h.closeUp()
			if name := leakedFrom(body); name != "" || errors.Is(err, errForbidden) {
				if name == "" {
					name = "in the trailer"
				}
				lv := Verdict{Block: true, Reason: "surrogate_leak", Detail: "secret " + name + " tried to leave to " + host}
				if !secure && b.allowedTo(name, host) {
					lv = Verdict{Block: true, Reason: "surrogate_insecure", Detail: "secret " + name + " is only sent over HTTPS"}
				}
				p.reportVerdict(c, host, lv, sent.n, 0)
				p.traffic(c, host, sent.n, 0, "block")
				writeBlock(client, lv.Reason, lv.Detail)
				return true, nil
			}
			if reused && bodyDone && attempt == 0 && staleConn(err) {
				continue
			}
			p.failed(client, c, host, port, stageSend, err)
			return true, nil
		}
		up.used = true
		if req.ContentLength < 0 && rr.body != nil {
			if fv := g.Uploaded(c, host, sent.n-int64(len(head))); fv.Flag {
				p.reportVerdict(c, host, fv, sent.n, 0)
			}
		}
		done, down, retry, err := p.relayResponse(h, up, req, c, host, port, swapHost)
		if retry {
			h.closeUp()
			if reused && bodyDone && attempt == 0 {
				continue
			}
			p.failed(client, c, host, port, stageAnswer, io.ErrUnexpectedEOF)
			return true, nil
		}
		p.traffic(c, host, sent.n, down, verdictName(v))
		if done {
			h.closeUp()
		}
		return done, err
	}
}

// sendRequest writes the request to the origin: its head as changed by out,
// then body in the request's own framing.
func (p *Proxy) sendRequest(up *originConn, rr *rawRequest, out outHead, body io.Reader, swaps []swap) error {
	bw := bufio.NewWriterSize(up.conn, 32<<10)
	if err := rr.writeHead(bw, out); err != nil {
		return err
	}
	var b io.Reader
	if rr.body != nil {
		b = body
	}
	if err := rr.writeBody(bw, b, swaps); err != nil {
		return err
	}
	return bw.Flush()
}

// failed answers the box for an origin that could not be reached or did not
// answer, logs it (the box sees only the answer) and counts it. A lookup
// error's own text names the nameserver from resolv.conf, which is not the one
// asked when the control plane named upstreams (see Resolver), so the log
// carries the classified sentence, not the raw error.
func (p *Proxy) failed(client io.Writer, c *Client, host string, port int, stage string, err error) {
	f := upstreamFailure(stage, host, port, err)
	log.Printf("egress: %s %s:%d: %s (%s)", stage, host, port, f.text, f.reason)
	if f.block {
		p.reportVerdict(c, host, Verdict{Block: true, Reason: f.reason, Detail: f.text}, 0, 0)
		p.traffic(c, host, 0, 0, "block")
	} else {
		p.traffic(c, host, 0, 0, "")
	}
	writeFailure(client, f)
}

// relayResponse streams the origin's answer back. For a host a surrogate goes
// to, the real value is written back to the stand-in in its headers and body
// (decoded first if the origin compressed it anyway). An upgrade (WebSocket)
// becomes a splice once the 101 is through. retry reports an origin that had
// closed the connection before answering anything, with nothing written to
// the box: the request may be sent again on a new one.
func (p *Proxy) relayResponse(h *h1conn, up *originConn, req *http.Request, c *Client, host string, port int, swapHost bool) (done bool, down int64, retry bool, err error) {
	client := h.client
	obr := up.br
	cw := &countWriter{w: client}
	// A site that takes the request and then says nothing would hold the box
	// until its own client gave up, with no word of why. It has answerTimeout
	// to start answering; once the headers are in nothing is timed, so a
	// slow download or a long stream goes on.
	_ = up.conn.SetReadDeadline(time.Now().Add(answerTimeout))
	if _, err := obr.Peek(1); err != nil && staleConn(err) {
		_ = up.conn.SetReadDeadline(time.Time{})
		return true, 0, true, nil
	}
	resp, err := http.ReadResponse(obr, req)
	// An interim answer (103 Early Hints, a 100 the origin sent anyway) is
	// passed on and the real one read after it: taking it for the answer
	// would close the origin with the response still to come, and leave the
	// box waiting for it on a connection the gateway thinks is done.
	for err == nil && resp.StatusCode >= 100 && resp.StatusCode < 200 && resp.StatusCode != http.StatusSwitchingProtocols {
		if err := writeInterim(cw, resp); err != nil {
			return true, cw.n, false, err
		}
		resp, err = http.ReadResponse(obr, req)
	}
	_ = up.conn.SetReadDeadline(time.Time{})
	if err != nil {
		p.failed(client, c, host, port, stageAnswer, err)
		return true, cw.n, false, nil
	}
	defer resp.Body.Close()
	// Alt-Svc offers HTTP/3 over UDP, which the gateway does not carry: a
	// browser that took it up would race QUIC against every request and mark
	// the origin broken.
	resp.Header.Del("Alt-Svc")
	g := p.Guard()
	b := g.State.bot(c)
	if swapHost {
		b.swapBackHeader(resp.Header)
	}

	if resp.StatusCode == http.StatusSwitchingProtocols {
		if err := resp.Write(cw); err != nil {
			return true, cw.n, false, err
		}
		var dr io.Reader = obr
		if swapHost {
			dr = newReplacer(obr, b.backSwaps())
		}
		spliceRW(h.br, client, dr, up.conn)
		return true, cw.n, false, nil
	}

	if swapHost && hasBody(req, resp) {
		if enc := strings.TrimSpace(resp.Header.Get("Content-Encoding")); enc != "" && !strings.EqualFold(enc, "identity") {
			dec, err := decoder(enc, resp.Body)
			if err != nil {
				writeAnswer(client, http.StatusBadGateway, "bad_answer", "Silo network filter: "+host+" answered in an encoding the filter cannot read ("+enc+"), so the answer cannot be passed on.")
				return true, 0, false, nil
			}
			resp.Body = io.NopCloser(dec)
			resp.Header.Del("Content-Encoding")
			resp.Header.Del("Content-Length")
			resp.ContentLength = -1
			if resp.ProtoAtLeast(1, 1) {
				resp.TransferEncoding = []string{"chunked"}
			} else {
				resp.Close = true
			}
		}
		resp.Body = io.NopCloser(newReplacer(resp.Body, b.backSwaps()))
	}

	head, pre, err := peekHead(resp.Body)
	if err != nil && err != io.EOF {
		p.failed(client, c, host, port, stageBody, err)
		return true, 0, false, nil
	}
	if v := g.CheckResponse(c, host, head, resp.Header.Get("Content-Type")); v.Flag {
		p.reportVerdict(c, host, v, 0, 0)
	}
	resp.Body = io.NopCloser(pre)
	resp.Close = resp.Close || req.Close
	if err := resp.Write(cw); err != nil {
		return true, cw.n, false, err
	}
	return resp.Close, cw.n, false, nil
}

// writeInterim passes a 1xx answer on as it came: a status line and headers,
// never a body or a length (http.Response.Write would add one).
func writeInterim(w io.Writer, resp *http.Response) error {
	if _, err := fmt.Fprintf(w, "HTTP/1.1 %d %s\r\n", resp.StatusCode, http.StatusText(resp.StatusCode)); err != nil {
		return err
	}
	if err := resp.Header.Write(w); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\r\n")
	return err
}

// hasBody reports whether an answer to req carries a body at all.
func hasBody(req *http.Request, resp *http.Response) bool {
	if req.Method == http.MethodHead {
		return false
	}
	s := resp.StatusCode
	return !(s >= 100 && s < 200 || s == http.StatusNoContent || s == http.StatusNotModified)
}

// decoder reads a body in the encoding the origin chose.
func decoder(enc string, r io.Reader) (io.Reader, error) {
	switch strings.ToLower(enc) {
	case "gzip", "x-gzip":
		return gzip.NewReader(r)
	case "deflate":
		return zlib.NewReader(r)
	case "br":
		return brotli.NewReader(r), nil
	case "zstd":
		d, err := zstd.NewReader(r)
		if err != nil {
			return nil, err
		}
		return d.IOReadCloser(), nil
	}
	return nil, fmt.Errorf("unknown encoding %q", enc)
}

// countWriter counts what went back to the client, for the traffic rows.
type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.n += int64(n)
	return n, err
}

// countReader counts what went to the origin.
type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n += int64(n)
	return n, err
}

// handleConnect answers a proxy CONNECT: a plain TLS splice for a pass-through
// host, a MITM otherwise.
func (p *Proxy) handleConnect(ctx context.Context, client net.Conn, br *bufio.Reader, c *Client, req *http.Request) (bool, error) {
	host, port := hostPort(req.Host, 443)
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
		up, err := p.dial(ctx, g, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			p.failed(client, c, host, port, stageDial, err)
			return true, nil
		}
		defer up.Close()
		if _, err := io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			return true, err
		}
		splice(br, client, up)
		return true, nil
	}
	if _, err := io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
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

// transparentTLS handles a raw TLS connection on 443: it reads the hello to
// learn the host, then splices or MITMs.
func (p *Proxy) transparentTLS(ctx context.Context, conn net.Conn, c *Client) error {
	_ = conn.SetReadDeadline(time.Now().Add(helloTimeout))
	raw, sni, err := readClientHello(conn)
	if err != nil {
		return err
	}
	host := NormHost(sni)
	if host == "" {
		return errors.New("no SNI in the hello")
	}
	g := p.Guard()
	if g.State.passThrough(c, host) {
		_ = conn.SetReadDeadline(time.Time{})
		if v := p.passVerdict(ctx, g, c, host, 443); v.Block {
			// No TLS to answer in: the box sees the connection end.
			return nil
		}
		up, err := p.dial(ctx, g, "tcp", net.JoinHostPort(host, "443"))
		if err != nil {
			return err
		}
		defer up.Close()
		splice(io.MultiReader(bytes.NewReader(raw), conn), conn, up)
		return nil
	}
	return p.mitm(ctx, conn, conn, raw, c, host, 443)
}

// mitm decrypts the client and serves its requests to host. src reads the
// client (a CONNECT's buffered reader, or the conn); raw is the hello when it
// was already read off it.
func (p *Proxy) mitm(ctx context.Context, client net.Conn, src io.Reader, raw []byte, c *Client, host string, port int) error {
	g := p.Guard()
	if g.State == nil || g.State.ca == nil {
		// The CA went away under this connection: splice, judged as one.
		if v := p.passVerdict(ctx, g, c, host, port); v.Block {
			return nil
		}
		up, err := p.dial(ctx, g, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return err
		}
		defer up.Close()
		splice(clientReader(src, raw), client, up)
		return nil
	}
	_ = client.SetReadDeadline(time.Now().Add(helloTimeout))
	if raw == nil {
		r, sni, err := readClientHello(src)
		if err != nil {
			return err
		}
		raw = r
		if hello := NormHost(sni); hello != "" {
			host = hello
		}
	}
	// The origin is reached before the box's handshake is answered, with the
	// box's own hello: the box is then offered exactly the protocol the
	// origin chose from its list, and speaks it to the gateway as it would
	// have to the origin. A host the lists refuse is not reached at all, and
	// one that cannot be reached is told to the box in words once it asks.
	var up *originConn
	var failStage string
	var failErr error
	if hv := g.CheckHost(ctx, c, host, port, "https"); !hv.Block {
		up, failStage, failErr = p.dialOrigin(ctx, g, c, host, port, true, raw, "")
	}
	proto := ""
	if up != nil {
		proto = up.proto
	}
	tlsConn := tls.Server(&prefixConn{Conn: client, r: clientReader(src, raw)}, serverTLSConfig(g.State.ca, proto))
	hctx, cancel := context.WithTimeout(ctx, helloTimeout)
	err := tlsConn.HandshakeContext(hctx)
	cancel()
	if err != nil {
		if up != nil {
			up.Close()
		}
		// The box refused the gateway's certificate (a stale CA after a
		// rotation, a client with its own trust store): say so, because the
		// box only sees a broken connection. A connection closed before the
		// handshake ends is a browser dropping a socket it opened ahead of
		// need, which is nothing to report.
		if !errors.Is(err, io.EOF) && !errors.Is(err, syscall.ECONNRESET) {
			log.Printf("egress: tls from a client for %s: %v", host, err)
		}
		return err
	}
	_ = client.SetReadDeadline(time.Time{})
	if up != nil && up.proto == "h2" {
		if tlsConn.ConnectionState().NegotiatedProtocol == "h2" {
			return p.relayH2(ctx, tlsConn, up, c, host, port)
		}
		// Cannot happen with the box's own list, but an origin speaking
		// HTTP/2 to a box speaking HTTP/1.1 cannot be relayed: the next
		// request makes an HTTP/1.1 connection.
		up.Close()
		up = nil
	}
	h := &h1conn{client: tlsConn, br: bufio.NewReader(tlsConn), c: c, tlsHost: host, defPort: port,
		hello: raw, up: up, failStage: failStage, failErr: failErr}
	return p.serveHTTP(ctx, h)
}

// payloadOf is the text the shape checks read: the request line, its headers
// and a capped prefix of the body.
func payloadOf(req *http.Request, body []byte) string {
	var b strings.Builder
	b.WriteString(req.Method)
	b.WriteByte(' ')
	b.WriteString(req.URL.RequestURI())
	b.WriteByte('\n')
	_ = req.Header.Write(&b)
	if len(body) > 0 {
		b.WriteByte('\n')
		if len(body) > payloadCap {
			b.Write(body[:payloadCap])
		} else {
			b.Write(body)
		}
	}
	return b.String()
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

// peekHead reads the start of a body, enough to know a program by its magic,
// and returns it with a reader that replays it before the rest. It never waits
// for more than the first few bytes: a stream of small events goes on as each
// arrives.
func peekHead(r io.Reader) ([]byte, io.Reader, error) {
	buf := make([]byte, headPeek)
	n := 0
	var err error
	for n < 4 && err == nil {
		var m int
		m, err = r.Read(buf[n:])
		n += m
	}
	head := buf[:n]
	return head, io.MultiReader(bytes.NewReader(head), r), err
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
// from a site that answered with the same status.
func writeAnswer(w io.Writer, code int, reason, msg string) {
	body := msg + "\n"
	fmt.Fprintf(w, "HTTP/1.1 %d %s\r\nContent-Type: text/plain; charset=utf-8\r\nX-Silo-Filter: %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		code, http.StatusText(code), reason, len(body), body)
}

// splice copies both ways until either side ends, half-closing as it goes.
func splice(src io.Reader, client net.Conn, up net.Conn) { spliceRW(src, client, up, up) }

// spliceRW is splice with each side's reader given: what a buffered reader
// already holds must not be lost.
func spliceRW(clientR io.Reader, client net.Conn, upR io.Reader, up net.Conn) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(up, clientR); closeWrite(up); done <- struct{}{} }()
	go func() { _, _ = io.Copy(client, upR); closeWrite(client); done <- struct{}{} }()
	<-done
	<-done
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
		return
	}
	_ = c.SetReadDeadline(time.Now())
}
