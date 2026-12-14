package egress

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// The HTTP/1.1 wire. Messages are passed on as they were written, line for
// line, so they are read here and not by net/http: its readers give back a
// tidied message (names canonicalised, headers sorted) and turn down a good
// deal that browsers send and take, which to the box would be a site that
// works everywhere but here.
//
// A request's framing is read strictly: where it ends decides what the filter
// judges, so anything two readers could take differently is refused. An
// answer's is read as a browser does.
const (
	// maxHeadBytes bounds a message's first line and headers, as net/http's
	// server does.
	maxHeadBytes = 1 << 20
	// maxChunkLine bounds a chunk's size line, extensions included.
	maxChunkLine = 16 << 10
)

var errHeadTooLarge = errors.New("the headers are too large")

// badRequest is a request the gateway does not serve, told to the box in
// words.
type badRequest struct {
	status int
	msg    string
}

func (e *badRequest) Error() string { return e.msg }

func bad(msg string) error { return &badRequest{status: http.StatusBadRequest, msg: msg} }

// wireHead is a message's first line and header lines as they came, without
// their line ends.
type wireHead struct {
	line  string
	lines []string
}

// readHead reads a message's first line and headers, through the empty line,
// skipping empty lines before the first as RFC 9112 asks.
func readHead(br *bufio.Reader) (wireHead, error) {
	var h wireHead
	size := 0
	var line []byte
	for {
		frag, err := br.ReadSlice('\n')
		if size += len(frag); size > maxHeadBytes {
			return h, errHeadTooLarge
		}
		line = append(line, frag...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			if err == io.EOF && size > 0 {
				err = io.ErrUnexpectedEOF
			}
			return h, err
		}
		s := strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r")
		line = line[:0]
		switch {
		case s == "" && h.line == "":
			// Before the message.
		case s == "":
			return h, nil
		case h.line == "":
			h.line = s
		default:
			h.lines = append(h.lines, s)
		}
	}
}

// lineName is a header line's name as written.
func lineName(l string) string {
	if i := strings.IndexByte(l, ':'); i >= 0 {
		return strings.TrimSpace(l[:i])
	}
	return ""
}

// lineValue is a header line's value without the space around it.
func lineValue(l string) string {
	if i := strings.IndexByte(l, ':'); i >= 0 {
		return strings.Trim(l[i+1:], " \t")
	}
	return ""
}

// values are the values of every header named name, in order.
func (h *wireHead) values(name string) []string {
	var out []string
	for _, l := range h.lines {
		if strings.EqualFold(lineName(l), name) {
			out = append(out, lineValue(l))
		}
	}
	return out
}

func (h *wireHead) get(name string) string {
	if v := h.values(name); len(v) > 0 {
		return v[0]
	}
	return ""
}

// tokens are the lower-cased elements of a list header.
func (h *wireHead) tokens(name string) []string {
	var out []string
	for _, v := range h.values(name) {
		for _, t := range strings.Split(v, ",") {
			if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

func (h *wireHead) hasToken(name, token string) bool {
	for _, t := range h.tokens(name) {
		if t == token {
			return true
		}
	}
	return false
}

// closes reports whether the message says the connection ends with it, as an
// HTTP/1.0 one does unless it says otherwise.
func (h *wireHead) closes(minor int) bool {
	if h.hasToken("Connection", "close") {
		return true
	}
	return minor == 0 && !h.hasToken("Connection", "keep-alive") && !h.hasToken("Proxy-Connection", "keep-alive")
}

// text is the head as the shape checks read it.
func (h *wireHead) text() string { return strings.Join(h.lines, "\n") }

// rawRequest is one HTTP/1.1 request as the box wrote it: its own bytes are
// what goes to the origin, so header order, case and spacing stay the
// client's and nothing is added in its name.
type rawRequest struct {
	wireHead
	method, target string
	minor          int
	// uri is the path and query. scheme and authority are set when target
	// named them itself (a request to a proxy); authority alone for CONNECT.
	scheme, authority, uri string
	// host is the Host header.
	host string
	// body reads the body decoded from its framing, nil when there is none;
	// length is its size, -1 when chunked.
	body   io.Reader
	length int64
	chunks *chunkReader
}

func (rr *rawRequest) chunked() bool { return rr.chunks != nil }

// trailer is the chunked body's trailer section, once the body has been read
// to its end.
func (rr *rawRequest) trailer() []string {
	if rr.chunks == nil {
		return nil
	}
	return rr.chunks.trailer
}

// readRawRequest reads one request off br.
func readRawRequest(br *bufio.Reader) (*rawRequest, error) {
	h, err := readHead(br)
	if err != nil {
		return nil, err
	}
	rr := &rawRequest{wireHead: h}
	method, rest, ok1 := strings.Cut(h.line, " ")
	target, proto, ok2 := strings.Cut(rest, " ")
	if !ok1 || !ok2 || !isToken(method) || target == "" || hasControl(target) {
		return nil, bad("the request line could not be read.")
	}
	switch proto {
	case "HTTP/1.1":
		rr.minor = 1
	case "HTTP/1.0":
	default:
		return nil, &badRequest{status: http.StatusHTTPVersionNotSupported, msg: "only HTTP/1.1 and HTTP/1.0 are served here."}
	}
	rr.method, rr.target = method, target
	for _, l := range h.lines {
		// A folded line, one with no name, a space before the colon, a bare
		// CR: ways to make two readers of one request disagree.
		i := strings.IndexByte(l, ':')
		if i <= 0 || !isToken(l[:i]) || strings.ContainsAny(l, "\r\x00") {
			return nil, bad("a header line could not be read.")
		}
	}
	hosts := h.values("Host")
	if len(hosts) > 1 {
		return nil, bad("the request names more than one Host.")
	}
	if len(hosts) == 1 {
		rr.host = hosts[0]
	}
	switch {
	case method == http.MethodConnect:
		rr.authority = target
	case target[0] == '/' || target == "*":
		rr.uri = target
	default:
		scheme, after, ok := strings.Cut(target, "://")
		if !ok || (!strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https")) {
			return nil, bad("the request's address could not be read.")
		}
		end := strings.IndexAny(after, "/?#")
		if end < 0 {
			end = len(after)
		}
		rr.scheme, rr.authority, rr.uri = strings.ToLower(scheme), after[:end], after[end:]
		if at := strings.LastIndexByte(rr.authority, '@'); at >= 0 {
			rr.authority = rr.authority[at+1:]
		}
		if !strings.HasPrefix(rr.uri, "/") {
			rr.uri = "/" + rr.uri
		}
	}

	te, cl := h.values("Transfer-Encoding"), h.values("Content-Length")
	switch {
	case len(te) > 0:
		if rr.minor == 0 || len(te) > 1 || !strings.EqualFold(te[0], "chunked") {
			return nil, &badRequest{status: http.StatusNotImplemented, msg: "the only Transfer-Encoding served is chunked."}
		}
		rr.length = -1
		rr.chunks = &chunkReader{br: br}
		rr.body = rr.chunks
	case len(cl) > 0:
		n, err := bodyLength(cl)
		if err != nil {
			return nil, bad("the request's Content-Length could not be read.")
		}
		if rr.length = n; n > 0 {
			rr.body = &sizedReader{br: br, left: n}
		}
	}
	return rr, nil
}

// isToken reports whether s is a method or header name by RFC 9110.
func isToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		if strings.IndexByte("!#$%&'*+-.^_`|~", c) < 0 {
			return false
		}
	}
	return true
}

func hasControl(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x21 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

// bodyLength reads a message's Content-Length, which may be said more than
// once only if it is the same each time.
func bodyLength(vs []string) (int64, error) {
	out := int64(-1)
	for _, v := range vs {
		for _, f := range strings.Split(v, ",") {
			f = strings.TrimSpace(f)
			if f == "" || strings.Trim(f, "0123456789") != "" {
				return 0, errors.New("not a length")
			}
			n, err := strconv.ParseInt(f, 10, 64)
			if err != nil || (out >= 0 && n != out) {
				return 0, errors.New("not one length")
			}
			out = n
		}
	}
	if out < 0 {
		return 0, errors.New("no length")
	}
	return out, nil
}

// sizedReader reads a body of a known size off a connection. A deadline that
// passes ends nothing: the next Read goes on.
type sizedReader struct {
	br   *bufio.Reader
	left int64
}

func (s *sizedReader) Read(p []byte) (int, error) {
	if s.left == 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > s.left {
		p = p[:s.left]
	}
	n, err := s.br.Read(p)
	s.left -= int64(n)
	if err == io.EOF && s.left > 0 {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// chunkReader reads a chunked body and its trailer off a connection. A
// deadline that passes ends nothing: the next Read goes on where it was.
type chunkReader struct {
	br *bufio.Reader
	// lenient takes an answer whose connection ends right after its last
	// chunk: everything came but the empty line.
	lenient bool

	state   int
	left    int64
	line    []byte
	size    int
	trailer []string
	err     error
}

const (
	chunkSize = iota
	chunkData
	chunkEnd
	chunkTrailer
	chunkDone
)

var errChunk = errors.New("a chunk could not be read")

func (c *chunkReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		if c.err != nil {
			return 0, c.err
		}
		switch c.state {
		case chunkDone:
			return 0, io.EOF
		case chunkData:
			if int64(len(p)) > c.left {
				p = p[:c.left]
			}
			n, err := c.br.Read(p)
			if c.left -= int64(n); c.left == 0 {
				c.state = chunkEnd
			}
			if n > 0 {
				// An error comes again with the next Read.
				return n, nil
			}
			if err != nil {
				return 0, c.broke(err)
			}
			continue
		}
		l, err := c.readLine()
		if err != nil {
			if c.lenient && c.state == chunkTrailer && err == io.EOF {
				c.state = chunkDone
				continue
			}
			return 0, c.broke(err)
		}
		switch c.state {
		case chunkSize:
			size, _, _ := strings.Cut(l, ";")
			n, err := strconv.ParseUint(strings.Trim(size, " \t"), 16, 63)
			if err != nil {
				c.err = errChunk
				continue
			}
			if c.left, c.state = int64(n), chunkData; n == 0 {
				c.state = chunkTrailer
			}
		case chunkEnd:
			if l != "" {
				c.err = errChunk
				continue
			}
			c.state = chunkSize
		case chunkTrailer:
			if l == "" {
				c.state = chunkDone
				continue
			}
			if c.size += len(l); c.size > maxHeadBytes {
				c.err = errHeadTooLarge
				continue
			}
			c.trailer = append(c.trailer, l)
		}
	}
}

// broke keeps what ended the body, unless it was only a deadline.
func (c *chunkReader) broke(err error) error {
	if isDeadline(err) {
		return err
	}
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	c.err = err
	return err
}

// readLine reads one line without its end, keeping what came of it when the
// connection has no more to give yet.
func (c *chunkReader) readLine() (string, error) {
	for {
		frag, err := c.br.ReadSlice('\n')
		c.line = append(c.line, frag...)
		if len(c.line) > maxChunkLine {
			return "", errChunk
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return "", err
		}
		l := strings.TrimSuffix(strings.TrimSuffix(string(c.line), "\n"), "\r")
		c.line = c.line[:0]
		return l, nil
	}
}

// outHead is how a request's head is changed on its way to the origin.
type outHead struct {
	// target replaces the request-target ("" keeps it): an absolute URI from
	// the proxy door becomes the origin's own form.
	target string
	// host is the Host header's value. The box's is overwritten (in its own
	// place) when it names anything else: the verdict judged this host, and a
	// different Host on the same connection is domain fronting.
	host string
	// drop reports a header (lower-cased name) that does not go on.
	drop func(name string) bool
	// value rewrites a header's value (the surrogate swap); nil keeps all.
	value func(v string) string
}

// writeHead writes the request's line and headers to w as changed by o, keeping
// every line it does not change byte for byte.
func (rr *rawRequest) writeHead(w io.Writer, o outHead) error {
	var b strings.Builder
	line := rr.line
	if o.target != "" {
		line = rr.method + " " + o.target + " HTTP/1." + strconv.Itoa(rr.minor)
	}
	b.WriteString(line)
	b.WriteString("\r\n")
	if rr.host == "" && len(rr.values("Host")) == 0 {
		// A request that named no host (HTTP/1.0) gets one right after its
		// line, where clients put it.
		b.WriteString("Host: " + o.host + "\r\n")
	}
	for _, l := range rr.lines {
		name := lineName(l)
		lower := strings.ToLower(name)
		if o.drop != nil && o.drop(lower) {
			continue
		}
		v := lineValue(l)
		switch {
		case lower == "host":
			if !strings.EqualFold(v, o.host) {
				l = name + ": " + o.host
			}
		case o.value != nil:
			if nv := o.value(v); nv != v {
				l = name + ": " + nv
			}
		}
		b.WriteString(l)
		b.WriteString("\r\n")
	}
	b.WriteString("\r\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// rawAnswer is an origin's answer as it wrote it.
type rawAnswer struct {
	wireHead
	status, minor int
	// body reads the body decoded from its framing, nil when there is none.
	// It is chunked, sized, or runs until the origin closes (toEnd).
	body   io.Reader
	chunks *chunkReader
	toEnd  bool
	// coded names a Transfer-Encoding other than chunked, which leaves the
	// body as the box must undo it and the gateway cannot read it.
	coded string
}

// readRawAnswer reads one answer to a request made with method off br.
func readRawAnswer(br *bufio.Reader, method string) (*rawAnswer, error) {
	h, err := readHead(br)
	if err != nil {
		return nil, err
	}
	a := &rawAnswer{}
	// "HTTP/1.1 200 OK", and what servers make of it: no reason, more than one
	// space, another version.
	proto, rest, _ := strings.Cut(h.line, " ")
	rest = strings.TrimLeft(rest, " ")
	if len(proto) < 5 || !strings.EqualFold(proto[:5], "HTTP/") || len(rest) < 3 {
		return nil, fmt.Errorf("its first line is %.60q", h.line)
	}
	if a.status, err = strconv.Atoi(rest[:3]); err != nil || a.status < 100 {
		return nil, fmt.Errorf("its first line is %.60q", h.line)
	}
	if !strings.HasSuffix(proto, "/1.0") {
		a.minor = 1
	}
	a.line = h.line
	for _, l := range h.lines {
		if l[0] == ' ' || l[0] == '\t' {
			// A folded header is one line.
			if n := len(a.lines); n > 0 {
				a.lines[n-1] += " " + strings.TrimLeft(l, " \t")
			}
			continue
		}
		if lineName(l) == "" {
			// Not a header; browsers pass over it.
			continue
		}
		a.lines = append(a.lines, strings.ReplaceAll(l, "\r", " "))
	}
	if !hasBody(method, a.status) {
		return a, nil
	}
	te := a.tokens("Transfer-Encoding")
	for _, t := range te {
		if t != "chunked" && t != "identity" {
			a.coded = t
		}
	}
	if len(te) > 0 && te[len(te)-1] == "chunked" {
		a.chunks = &chunkReader{br: br, lenient: true}
		a.body = a.chunks
		return a, nil
	}
	if cl := a.values("Content-Length"); len(cl) > 0 {
		if n, err := bodyLength(cl); err == nil {
			a.body = &sizedReader{br: br, left: n}
			return a, nil
		} else if len(cl) > 1 {
			return nil, errors.New("it gives more than one length")
		}
	}
	a.body, a.toEnd = br, true
	return a, nil
}

// hasBody reports whether an answer with status to a request made with method
// carries a body at all.
func hasBody(method string, status int) bool {
	if method == http.MethodHead {
		return false
	}
	return status >= 200 && status != http.StatusNoContent && status != http.StatusNotModified
}

// writeHead writes the answer's line and headers as they came, each header as
// keep has it: kept with the value it gives back, or left out. add goes after
// them.
func (a *rawAnswer) writeHead(w io.Writer, keep func(name, value string) (string, bool), add ...string) error {
	var b strings.Builder
	b.WriteString(a.line)
	b.WriteString("\r\n")
	for _, l := range a.lines {
		name, v := lineName(l), lineValue(l)
		nv, ok := keep(strings.ToLower(name), v)
		if !ok {
			continue
		}
		if nv != v {
			l = name + ": " + nv
		}
		b.WriteString(l)
		b.WriteString("\r\n")
	}
	for _, l := range add {
		b.WriteString(l)
		b.WriteString("\r\n")
	}
	b.WriteString("\r\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// framer writes a body in a message's framing: chunk by chunk, as it comes, or
// as it is.
type framer struct {
	w       io.Writer
	chunked bool
	buf     bytes.Buffer
}

func (f *framer) Write(p []byte) (int, error) {
	if !f.chunked {
		return f.w.Write(p)
	}
	if len(p) == 0 {
		return 0, nil
	}
	// One write: a chunk must not go out in three packets.
	f.buf.Reset()
	fmt.Fprintf(&f.buf, "%x\r\n", len(p))
	f.buf.Write(p)
	f.buf.WriteString("\r\n")
	if _, err := f.w.Write(f.buf.Bytes()); err != nil {
		return 0, err
	}
	return len(p), nil
}

// end writes what comes after the last byte: for a chunked body the last chunk
// and the trailer.
func (f *framer) end(trailer []string) error {
	if !f.chunked {
		return nil
	}
	var b strings.Builder
	b.WriteString("0\r\n")
	for _, l := range trailer {
		b.WriteString(l)
		b.WriteString("\r\n")
	}
	b.WriteString("\r\n")
	_, err := io.WriteString(f.w, b.String())
	return err
}
