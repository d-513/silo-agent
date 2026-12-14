package egress

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const (
	// idleTimeout is how long a box's connection may sit between requests:
	// longer than browsers and origins keep one, so one of them ends it.
	idleTimeout = 5 * time.Minute
	// headTimeout is how long a request's headers may take once begun.
	headTimeout = time.Minute
	// bodyHeadWait is how long a request's body is waited for before its
	// verdict, and only for a Bot that has stand-ins, whose leak is better
	// refused before anything went out. A streamed upload may send nothing
	// more for a long time.
	bodyHeadWait = 100 * time.Millisecond
)

// answerTimeout is how long an origin has, once the request is sent, to start
// answering. It is long, as other proxies have it (Squid's is 15 minutes): a
// box that has had enough leaves, which ends the request here too, and some
// answers, a model's above all, take minutes. A variable for tests.
var answerTimeout = 15 * time.Minute

// h1conn is one box connection served as HTTP/1.1, and the origin connection
// it keeps.
type h1conn struct {
	client net.Conn
	br     *wire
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
	failAt    time.Time
	// cut is set when an answer broke off: the box's connection must break
	// too, or what it got would pass for the whole. reset says only a reset
	// tells it so (an answer that ends where its connection does).
	cut, reset bool
}

// plain reports that the box speaks over bare TCP, where the end of what it
// sends says nothing of what it reads. Over TLS the closing alert is how a
// client leaves.
func (h *h1conn) plain() bool {
	_, ok := h.client.(*net.TCPConn)
	return ok
}

// closeUp drops the origin connection.
func (h *h1conn) closeUp() {
	if h.up != nil {
		h.up.Close()
		h.up.resume()
		h.up = nil
	}
}

// failedFor is how long an origin that could not be reached when the box
// connected is taken to be so still. A browser opens connections ahead of need,
// and the request that comes on one a minute later is worth a new try.
const failedFor = 5 * time.Second

func (h *h1conn) failed() bool {
	if h.failErr != nil && time.Since(h.failAt) > failedFor {
		h.failErr = nil
	}
	return h.failErr != nil
}

// origin is the connection a request to host:port goes over: the one kept
// while it is that origin's, else a new one. fresh skips the kept one (a
// request sent again after it was found closed).
func (h *h1conn) origin(ctx context.Context, p *Proxy, g *Guard, host string, port int, secure, fresh bool) (*originConn, string, error) {
	if u := h.up; u != nil {
		if !fresh && u.host == host && u.port == port && u.secure == secure {
			return u, "", nil
		}
		h.closeUp()
	}
	if h.failed() {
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

// next waits for the box's next request and reads it. Meanwhile the origin's
// connection is watched:
//
// One the box has used and the origin closes is the box's to lose, as it would
// have been without the gateway: its own is closed too, and a client sends a
// request that crossed with that again, as it must be ready to. One that was
// only opened ahead of need is another matter. A browser takes a connection
// that closes under its first request for a broken site, so the box's stays
// open and the request, when it comes, goes out on a new one.
func (h *h1conn) next() (*rawRequest, error) {
	_ = h.client.SetReadDeadline(time.Now().Add(idleTimeout))
	if h.up != nil {
		var gone func()
		if h.tlsHost != "" && h.up.used {
			gone = func() { _ = h.client.SetReadDeadline(time.Unix(1, 0)) }
		}
		h.up.watch(gone)
	}
	_, err := h.br.Peek(1)
	if h.up != nil && !h.up.resume() {
		h.closeUp()
	}
	if err != nil {
		return nil, err
	}
	_ = h.client.SetReadDeadline(time.Now().Add(headTimeout))
	rr, err := readRawRequest(h.br.Reader)
	// A body may take as long as it takes; the slot cap bounds how many.
	_ = h.client.SetReadDeadline(time.Time{})
	return rr, err
}

// serveHTTP serves the box connection's requests one after another.
func (p *Proxy) serveHTTP(ctx context.Context, h *h1conn) error {
	defer func() {
		h.closeUp()
		hangUp(h.client, h.cut, h.reset)
	}()
	for {
		rr, err := h.next()
		if err != nil {
			var br *badRequest
			switch {
			case errors.Is(err, errHeadTooLarge):
				writeAnswer(h.client, http.StatusRequestHeaderFieldsTooLarge, "bad_request", "Silo network filter: the request's headers are too large.")
			case errors.As(err, &br):
				writeAnswer(h.client, br.status, "bad_request", "Silo network filter: "+br.msg)
			}
			return err
		}
		done, err := p.handleRequest(ctx, h, rr)
		if err != nil || done {
			return err
		}
	}
}

// handleRequest judges and forwards one request. It reports whether the
// connection must end.
func (p *Proxy) handleRequest(ctx context.Context, h *h1conn, rr *rawRequest) (bool, error) {
	if rr.method == http.MethodConnect {
		if h.tlsHost != "" {
			writeBlock(h.client, "bad_request", "CONNECT inside a decrypted connection is not served.")
			return true, nil
		}
		return p.handleConnect(ctx, h.client, h.br, h.c, rr.authority)
	}
	host, port, secure := h.tlsHost, h.defPort, h.tlsHost != ""
	target := ""
	if !secure {
		switch rr.scheme {
		case "": // transparent, or plain inside a CONNECT: origin-form
			def := 80
			if h.defPort != 0 {
				def = h.defPort
			}
			host, port = hostPort(rr.host, def)
		case "https":
			// An absolute https URI (rare in a plain proxy): fetch it over TLS.
			host, port = hostPort(rr.authority, 443)
			secure = true
		default:
			host, port = hostPort(rr.authority, 80)
		}
	}
	if rr.scheme != "" {
		target = rr.uri
	}
	if host == "" {
		writeBlock(h.client, "bad_request", "The request names no host.")
		return true, nil
	}
	return p.forward(ctx, h, rr, host, port, secure, target)
}

// upload is a request's body on its way from the box: what was read of it is
// kept, as far as payloadCap, to be judged and to be sent again if the origin
// turns out to have closed the connection.
type upload struct {
	src  io.Reader
	kept []byte
	off  int
	// ended is set once src ended, past once more was read than is kept.
	ended, past bool
}

// Read gives what is kept first, then reads on.
func (u *upload) Read(p []byte) (int, error) {
	if u.off < len(u.kept) {
		n := copy(p, u.kept[u.off:])
		u.off += n
		return n, nil
	}
	if u.ended {
		return 0, io.EOF
	}
	n, err := u.src.Read(p)
	if room := payloadCap - len(u.kept); n > room {
		u.kept, u.past = append(u.kept, p[:room]...), true
	} else {
		u.kept = append(u.kept, p[:n]...)
	}
	u.off = len(u.kept)
	if err == io.EOF {
		u.ended = true
	}
	return n, err
}

// fill reads the body into kept for as long as wait, or (wait 0) as far as it
// has come already.
func (u *upload) fill(h *h1conn, wait time.Duration) error {
	if u.ended {
		return nil
	}
	until := time.Unix(1, 0)
	if wait > 0 {
		until = time.Now().Add(wait)
	}
	_ = h.client.SetReadDeadline(until)
	defer func() { _ = h.client.SetReadDeadline(time.Time{}) }()
	buf := make([]byte, 16<<10)
	for !u.ended && len(u.kept) < payloadCap {
		n, err := u.src.Read(buf[:min(len(buf), payloadCap-len(u.kept))])
		u.kept = append(u.kept, buf[:n]...)
		switch {
		case err == io.EOF:
			u.ended = true
		case isDeadline(err):
			return nil
		case err != nil:
			return err
		}
	}
	return nil
}

// again winds the body back to its start; it cannot be once more was read than
// is kept.
func (u *upload) again() bool {
	u.off = 0
	return !u.past
}

// forward sends one request on to host and its answer back. The body is never
// held whole: it streams through the surrogate swaps, which end the upload if a
// stand-in turns up where it must not go. What goes out is the box's own
// request line and header lines, changed only where the gateway must (see
// outHead).
func (p *Proxy) forward(ctx context.Context, h *h1conn, rr *rawRequest, host string, port int, secure bool, target string) (bool, error) {
	client, c := h.client, h.c
	expect := rr.hasToken("Expect", "100-continue")
	if expect {
		if _, err := io.WriteString(client, "HTTP/1.1 100 Continue\r\n\r\n"); err != nil {
			return true, err
		}
	}
	g := p.Guard()
	b := g.State.bot(c)
	body := &upload{src: rr.body, ended: rr.body == nil}
	wait := time.Duration(0)
	if len(b.surrogates) > 0 {
		wait = bodyHeadWait
	}
	if err := body.fill(h, wait); err != nil {
		if errors.Is(err, errChunk) {
			writeAnswer(client, http.StatusBadRequest, "bad_request", "Silo network filter: the request's body could not be read: "+plainErr(err)+".")
		}
		return true, nil
	}
	proto := "http"
	if secure {
		proto = "https"
	}
	size := rr.length
	if size < 0 {
		size = int64(len(body.kept))
	}
	// A request that goes out on the connection there is goes where that one
	// does; one whose origin could not be reached goes nowhere. Neither has
	// anything to look up.
	var addrs []netip.Addr
	if u := h.up; u != nil && u.host == host && u.port == port && u.secure == secure {
		addrs = u.addrs()
	} else if h.failed() {
		addrs = []netip.Addr{}
	}
	judged, counted := len(body.kept), size
	v := g.Check(ctx, Request{Client: c, Host: host, Port: port, Proto: proto, Method: rr.method,
		Path: rr.uri, Payload: payloadOf(rr.method, rr.uri, rr.text(), body.kept), Size: size, Secure: secure, Addrs: addrs})
	if v.Block {
		p.reportVerdict(c, host, v, 0, 0)
		p.traffic(c, host, 0, 0, "block")
		writeBlock(client, v.Reason, v.Detail)
		return true, nil
	}
	if v.Flag {
		p.reportVerdict(c, host, v, size, 0)
	}
	swapHost := secure && b.surrogateHost(host)
	hostValue := host
	if strings.Contains(host, ":") {
		hostValue = "[" + host + "]"
	}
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
			case "content-length":
				// Of a chunked body it is wrong, and which of the two is
				// believed must not be left to the origin.
				return rr.chunked()
			case "accept-encoding", "te", "sec-websocket-extensions":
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
	x := &exchange{p: p, h: h, rr: rr, out: out, body: body, swaps: b.bodySwaps(host, secure),
		g: g, b: b, c: c, host: host, port: port, secure: secure, swapHost: swapHost}
	safe := harmless(rr.method)

	for try := 1; ; try++ {
		up, stage, err := h.origin(ctx, p, g, host, port, secure, try > 1)
		if err != nil {
			p.failed(client, c, host, port, stage, err)
			return true, nil
		}
		mayBeStale := up.used || up.waited
		r := x.run(up)
		if v.Flag || r.sent == 0 {
			// Told already, or there was no body.
		} else if len(body.kept) > judged {
			// What was not there yet when the request was judged.
			if pv := g.CheckPayload(c, host, string(body.kept)); pv.Flag {
				v = pv
				p.reportVerdict(c, host, pv, r.sent, 0)
			}
		}
		if rr.length < 0 {
			if fv := g.Uploaded(c, host, r.sent-counted); fv.Flag {
				p.reportVerdict(c, host, fv, r.sent, 0)
			}
			counted = max(counted, r.sent)
		}
		if r.lost {
			// The box left; nobody is waiting for anything.
			p.traffic(c, host, r.sent, r.down, verdictName(v))
			return true, nil
		}
		if r.leak != "" {
			h.closeUp()
			lv := Verdict{Block: true, Reason: "surrogate_leak", Detail: "secret " + r.leak + " tried to leave to " + host}
			if !secure && b.allowedTo(r.leak, host) {
				lv = Verdict{Block: true, Reason: "surrogate_insecure", Detail: "secret " + r.leak + " is only sent over HTTPS"}
			}
			p.reportVerdict(c, host, lv, r.sent, 0)
			p.traffic(c, host, r.sent, 0, "block")
			if !r.answered {
				writeBlock(client, lv.Reason, lv.Detail)
			}
			h.cut = r.answered
			return true, nil
		}
		if r.badBody != nil {
			h.closeUp()
			p.traffic(c, host, r.sent, r.down, verdictName(v))
			h.cut = r.answered
			if !r.answered {
				writeAnswer(client, http.StatusBadRequest, "bad_request", "Silo network filter: the request's body could not be read: "+plainErr(r.badBody)+".")
			}
			return true, nil
		}
		if r.err != nil && !r.answered {
			h.closeUp()
			// The origin closed the connection without a word. On one that
			// had been open a while that is how a server lets go of it, and
			// the request never counted (browsers send any request again
			// then); on a new one it is an accident worth one more try when
			// asking twice does no harm.
			if staleConn(r.err) && !r.begun && body.again() && (mayBeStale && try == 1 || safe && try <= 2) {
				continue
			}
			p.failed(client, c, host, port, r.stage, r.err)
			return true, nil
		}
		up.used = true
		if r.upgraded {
			// A WebSocket, or whatever the two agreed on: no longer HTTP.
			var dr io.Reader = up.br
			if swapHost {
				dr = newReplacer(dr, b.backSwaps())
			}
			sent, down := spliceRW(h.br, client, dr, up.conn)
			r.sent, r.down = r.sent+sent, r.down+down
		}
		p.traffic(c, host, r.sent, r.down, verdictName(v))
		if r.err != nil {
			log.Printf("egress: answer %s:%d: broke off after %d bytes: %s", host, port, r.down, plainErr(r.err))
			h.cut, h.reset = true, r.toEnd
		}
		return r.last || r.upgraded || r.err != nil, nil
	}
}

// payloadOf is the text the shape checks read: the request line, its headers
// and a capped prefix of the body.
func payloadOf(method, uri, headers string, body []byte) string {
	var b strings.Builder
	b.WriteString(method)
	b.WriteByte(' ')
	b.WriteString(uri)
	b.WriteByte('\n')
	b.WriteString(headers)
	if len(body) > 0 {
		b.WriteByte('\n')
		b.Write(body[:min(len(body), payloadCap)])
	}
	return b.String()
}
