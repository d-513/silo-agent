package egress

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"strings"
)

// maxHeadBytes bounds a request's line and headers, as net/http's server does.
const maxHeadBytes = 1 << 20

var errHeadTooLarge = errors.New("the request's headers are too large")

// rawRequest is one HTTP/1.1 request as the box wrote it. req is its parsed
// form, which the verdict and the answer read; line and lines are its own
// bytes, which are what goes to the origin, so header order, case and spacing
// stay the client's and nothing is added in its name (Go's writer would sort
// the headers, canonicalise their names, and put in a User-Agent of its own).
type rawRequest struct {
	req   *http.Request
	line  string   // the request line, without CRLF
	lines []string // header lines, without CRLF, in order
	// body reads the body decoded from its framing; nil when there is none.
	body    io.Reader
	chunked bool
	// trailer is the chunked body's trailer section, filled once body has
	// read to its end: its lines, without CRLF.
	trailer []string
}

// readRawRequest reads one request off br.
func readRawRequest(br *bufio.Reader) (*rawRequest, error) {
	head, err := readHead(br)
	if err != nil {
		return nil, err
	}
	// net/http checks the request and works out its framing; its body is
	// read here, from br.
	req, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(head)))
	if err != nil {
		return nil, err
	}
	rr := &rawRequest{req: req}
	text := strings.TrimSuffix(string(head), "\r\n\r\n")
	text = strings.TrimSuffix(text, "\n\n")
	all := strings.Split(text, "\n")
	rr.line = strings.TrimSuffix(all[0], "\r")
	for _, l := range all[1:] {
		l = strings.TrimSuffix(l, "\r")
		if l == "" {
			continue
		}
		if l[0] == ' ' || l[0] == '\t' {
			// A folded header line: obsolete, and a way to make two readers
			// of one request disagree.
			return nil, errors.New("folded header lines are not served")
		}
		rr.lines = append(rr.lines, l)
	}
	switch {
	case len(req.TransferEncoding) > 0:
		rr.chunked = true
		rr.body = &chunkedBody{r: httputil.NewChunkedReader(br), br: br, rr: rr}
	case req.ContentLength > 0:
		rr.body = io.LimitReader(br, req.ContentLength)
	}
	req.Body = http.NoBody
	return rr, nil
}

// readHead reads a request's line and headers, through the empty line, skipping
// empty lines before the request line as RFC 9112 asks.
func readHead(br *bufio.Reader) ([]byte, error) {
	var head []byte
	lineStart := 0
	for {
		frag, err := br.ReadSlice('\n')
		if len(head)+len(frag) > maxHeadBytes {
			return nil, errHeadTooLarge
		}
		head = append(head, frag...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			if err == io.EOF && len(head) > 0 {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
		line := head[lineStart:]
		if len(bytes.TrimRight(line, "\r\n")) == 0 {
			if lineStart == 0 {
				head = head[:0]
				continue
			}
			return head, nil
		}
		lineStart = len(head)
	}
}

// chunkedBody reads a chunked body and then its trailer section, which the
// chunked reader leaves on the connection.
type chunkedBody struct {
	r    io.Reader
	br   *bufio.Reader
	rr   *rawRequest
	done bool
}

func (c *chunkedBody) Read(p []byte) (int, error) {
	if c.done {
		return 0, io.EOF
	}
	n, err := c.r.Read(p)
	if err == io.EOF {
		tr, terr := readHead(c.br)
		if terr != nil {
			return n, terr
		}
		for _, l := range strings.Split(strings.TrimRight(string(tr), "\r\n"), "\n") {
			if l = strings.TrimSuffix(l, "\r"); l != "" {
				c.rr.trailer = append(c.rr.trailer, l)
			}
		}
		c.done = true
	}
	return n, err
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
		line = rr.req.Method + " " + o.target + " " + rr.protoText()
	}
	b.WriteString(line)
	b.WriteString("\r\n")
	sawHost := false
	for _, l := range rr.lines {
		name := lineName(l)
		lower := strings.ToLower(name)
		if o.drop != nil && o.drop(lower) {
			continue
		}
		v := lineValue(l)
		switch {
		case lower == "host":
			if sawHost {
				continue
			}
			sawHost = true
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
	out := b.String()
	if !sawHost {
		// A request that named no host (HTTP/1.0) gets one right after its
		// line, where clients put it.
		i := len(line) + 2
		out = out[:i] + "Host: " + o.host + "\r\n" + out[i:]
	}
	out += "\r\n"
	_, err := io.WriteString(w, out)
	return err
}

// protoText is the request line's version, as written.
func (rr *rawRequest) protoText() string {
	if i := strings.LastIndexByte(rr.line, ' '); i >= 0 {
		return rr.line[i+1:]
	}
	return "HTTP/1.1"
}

// writeBody writes body to w in the request's own framing: chunked again for
// a chunked request (its trailer after, through the same swaps as the body),
// as is for a sized one.
func (rr *rawRequest) writeBody(w io.Writer, body io.Reader, swaps []swap) error {
	if !rr.chunked {
		if body == nil {
			return nil
		}
		_, err := io.Copy(w, body)
		return err
	}
	cw := httputil.NewChunkedWriter(w)
	if body != nil {
		if _, err := io.Copy(cw, body); err != nil {
			return err
		}
	}
	if err := cw.Close(); err != nil {
		return err
	}
	var b strings.Builder
	for _, l := range rr.trailer {
		fmt.Fprintf(&b, "%s\r\n", l)
	}
	b.WriteString("\r\n")
	tr := newReplacer(strings.NewReader(b.String()), swaps)
	_, err := io.Copy(w, tr)
	if err == nil && leakedFrom(tr) != "" {
		err = errForbidden
	}
	return err
}
