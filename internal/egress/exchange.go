package egress

import (
	"bufio"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// uploadLinger is how long what is left of a request's body is taken once its
// answer is complete. A client may read the answer only when it is done
// sending, and one whose connection closes under its upload often reports that
// instead of the answer it was sent.
const uploadLinger = 30 * time.Second

// exchange is one request sent and its answer passed back, both at once: an
// origin may answer while the request is still on its way (an upload it turns
// down), and one that waited for the upload to end first would lose the
// answer, or wait for ever.
type exchange struct {
	p                *Proxy
	h                *h1conn
	rr               *rawRequest
	out              outHead
	body             *upload
	swaps            []swap
	g                *Guard
	b                *botState
	c                *Client
	host             string
	port             int
	secure, swapHost bool

	// began is closed once the origin's answer is there, over once there is
	// no more of it to come.
	began, over chan struct{}
}

// result is how an exchange went.
type result struct {
	sent, down int64
	// begun is set once anything came back from the origin, answered once
	// the box was given the start of its answer.
	begun, answered bool
	// last says the box's connection ends with this answer.
	last bool
	// lost says the box's connection ended under it.
	lost bool
	// leak names the stand-in that stopped the upload.
	leak string
	// err is why there is no answer, or not all of it, met at stage.
	err   error
	stage string
	// badBody is why the box's own body could not be read.
	badBody error
	// toEnd says the answer ended where its connection did.
	toEnd bool
	// upgraded is set by a 101: what follows is no longer HTTP.
	upgraded bool
}

// sending is how the request's half went.
type sending struct {
	n    int64
	leak string
	// err is a failure to send, box one in reading the box's body.
	err, box error
	// vigil waits on the box once its request is all read.
	vigil *vigil
}

// answerClock times the origin's answer from when the request was all sent,
// whichever of the two halves gets there first.
type answerClock struct {
	mu   sync.Mutex
	conn net.Conn
	d    time.Duration
	over bool
}

func (a *answerClock) start(d time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.d = d; !a.over {
		_ = a.conn.SetReadDeadline(time.Now().Add(d))
	}
}

// again begins anew, if it was started: the origin said it is at work.
func (a *answerClock) again() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.d > 0 && !a.over {
		_ = a.conn.SetReadDeadline(time.Now().Add(a.d))
	}
}

func (a *answerClock) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.over {
		a.over = true
		_ = a.conn.SetReadDeadline(time.Time{})
	}
}

// run makes the exchange over up. Once it returns nothing of it is running and
// the box's connection is the caller's again.
func (x *exchange) run(up *originConn) result {
	h := x.h
	x.began, x.over = make(chan struct{}), make(chan struct{})
	clock := &answerClock{conn: up.conn}
	var gone atomic.Bool
	sent := make(chan sending, 1)
	go func() {
		s := sending{err: errors.New("the request could not be sent")}
		defer func() { sent <- s }()
		defer survive("a request's upload")
		s = x.send(up)
		switch {
		case s.leak != "" || s.box != nil:
			_ = up.conn.Close()
		case s.err != nil:
			// The origin stopped taking the request, which it does when it
			// has answered early: what it said may still be read, and what is
			// left of the upload goes nowhere.
			clock.start(peerTimeout)
			select {
			case <-x.began:
			case <-x.over:
			}
			select {
			case <-x.began:
				_, s.box = io.Copy(io.Discard, x.body)
			default:
			}
		default:
			clock.start(answerTimeout)
			// Nothing more is read from the box until this is answered, so
			// its leaving would go unnoticed and the origin would work on
			// for nobody.
			s.vigil = keepVigil(h.client, h.br.Reader, func(err error) {
				switch {
				case err == errSpoke:
				case err == io.EOF && h.plain():
					// It is done sending, which is not to say it left: a
					// script that pipes its request in closes that half and
					// reads the answer. One that did leave is met when it is
					// written to.
					clock.start(halfOpen)
				default:
					gone.Store(true)
					_ = up.conn.Close()
				}
			})
		}
	}()

	var r result
	func() {
		defer close(x.over)
		defer clock.stop()
		r = x.receive(up, clock)
	}()

	var s sending
	stopped := false
	if r.answered && r.err == nil && !r.lost && !r.upgraded {
		t := time.NewTimer(uploadLinger)
		select {
		case s = <-sent:
		case <-t.C:
			stopped = true
		}
		t.Stop()
	} else if !r.upgraded {
		stopped = true
	}
	if stopped {
		r.last = true
		_ = up.conn.Close()
		_ = h.client.SetReadDeadline(time.Unix(1, 0))
	}
	if stopped || r.upgraded {
		s = <-sent
	}
	if s.vigil != nil {
		s.vigil.stop()
	}
	_ = h.client.SetReadDeadline(time.Time{})

	r.sent, r.leak = s.n, s.leak
	switch {
	case gone.Load():
		r.lost = r.err != nil
	case s.box != nil && !(stopped && isDeadline(s.box)):
		if errors.Is(s.box, errChunk) {
			r.badBody = s.box
		} else {
			r.lost = true
		}
	}
	if s.err != nil {
		r.last = true
		if r.err != nil && !r.begun {
			r.err, r.stage = s.err, stageSend
		}
	}
	return r
}

// send writes the request: its head as changed by out, then its body in its own
// framing, each part as it comes from the box.
func (x *exchange) send(up *originConn) (s sending) {
	bw := bufio.NewWriterSize(up.conn, 32<<10)
	if s.err = x.rr.writeHead(bw, x.out); s.err != nil {
		return s
	}
	if x.rr.body == nil {
		s.err = bw.Flush()
		return s
	}
	// What came of the body goes out before more of it is waited for.
	x.h.br.before = func() { _ = bw.Flush() }
	defer func() { x.h.br.before = nil }()
	src := newReplacer(x.body, x.swaps)
	f := &framer{w: bw, chunked: x.rr.chunked()}
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			s.n += int64(n)
			if _, s.err = f.Write(buf[:n]); s.err != nil {
				return s
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			if s.leak = leakedFrom(src); s.leak == "" {
				s.box = err
			}
			return s
		}
	}
	trailer := x.rr.trailer()
	if len(trailer) > 0 && len(x.swaps) > 0 {
		tr := newReplacer(strings.NewReader(strings.Join(trailer, "\n")), x.swaps)
		out, err := io.ReadAll(tr)
		if err != nil {
			s.leak = leakedFrom(tr)
			return s
		}
		trailer = strings.Split(string(out), "\n")
	}
	if s.err = f.end(trailer); s.err == nil {
		s.err = bw.Flush()
	}
	return s
}

// receive reads the origin's answer and passes it to the box as it comes: the
// headers at once, then every part of the body when it arrives. Nothing waits
// for more to come, or a page that listens on a stream of events would hear
// nothing until the first one, however long that takes. For a host a surrogate
// goes to, the real value is written back to the stand-in on the way.
func (x *exchange) receive(up *originConn, clock *answerClock) (r result) {
	r.stage = stageAnswer
	var a *rawAnswer
	for {
		if _, r.err = up.br.Peek(1); r.err != nil {
			return r
		}
		r.begun = true
		if a, r.err = readRawAnswer(up.br.Reader, x.rr.method); r.err != nil {
			return r
		}
		if a.status >= 200 || a.status == 101 {
			break
		}
		// An interim answer (103 Early Hints, a 100 the origin sent anyway)
		// is passed on and the real one read after it.
		clock.again()
		if x.rr.minor == 0 {
			continue
		}
		if x.writeHead(x.h.client, a, nil) != nil {
			r.lost = true
			return r
		}
	}
	clock.stop()
	close(x.began)

	cw := &countWriter{w: x.h.client}
	defer func() { r.down = cw.n }()
	out := bufio.NewWriterSize(cw, 32<<10)
	up.br.before = func() { _ = out.Flush() }
	defer func() { up.br.before = nil }()
	if a.status == 101 {
		r.answered, r.upgraded = true, true
		if x.writeHead(out, a, nil) != nil || out.Flush() != nil {
			r.lost, r.upgraded = true, false
		}
		return r
	}

	// How the body reaches the box: in the origin's own framing, unless it has
	// to be decoded to be read.
	body := a.body
	f := &framer{w: out, chunked: a.chunks != nil}
	r.toEnd = a.toEnd
	dropped := map[string]bool{}
	var add []string
	if body != nil && x.swapHost {
		encs := a.tokens("Content-Encoding")
		unread := unknownEncoding(encs)
		if unread == "" {
			// It was not asked for either, and no browser undoes one.
			unread = a.coded
		}
		if unread != "" {
			r.answered, r.last = true, true
			writeAnswer(cw, 502, "bad_answer", "Silo network filter: "+x.host+" answered in an encoding the filter cannot read ("+unread+"), so the answer cannot be passed on.")
			return r
		}
		if plain := decoded(encs, body); plain != body {
			body = plain
			dropped["content-encoding"], dropped["content-length"] = true, true
			if a.chunks == nil && !a.toEnd {
				if a.minor == 1 && x.rr.minor == 1 {
					f.chunked = true
					add = append(add, "Transfer-Encoding: chunked")
				} else {
					r.toEnd = true
				}
			}
		}
		body = newReplacer(body, x.b.backSwaps())
	}
	if f.chunked && x.rr.minor == 0 {
		// The box does not know chunks; its answer ends with the connection.
		f.chunked, r.toEnd = false, true
		dropped["transfer-encoding"] = true
	}
	r.last = r.toEnd || a.closes(a.minor) || x.rr.closes(x.rr.minor)

	r.answered = true
	if x.writeHead(out, a, dropped, add...) != nil || body == nil && out.Flush() != nil {
		r.lost = true
		return r
	}
	if body == nil {
		return r
	}
	seen := x.sniff(a.get("Content-Type"))
	defer seen.end()
	buf := make([]byte, 32<<10)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			seen.add(buf[:n])
			if _, werr := f.Write(buf[:n]); werr != nil {
				r.lost = true
				return r
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			_ = out.Flush()
			r.err, r.stage = err, stageBody
			return r
		}
	}
	var trailer []string
	if a.chunks != nil {
		trailer = a.chunks.trailer
		if x.swapHost {
			for i, l := range trailer {
				trailer[i] = x.b.swapBack(l)
			}
		}
	}
	if f.end(trailer) != nil || out.Flush() != nil {
		r.lost = true
	}
	return r
}

// writeHead writes the answer's head to the box as the origin wrote it, less
// what the gateway takes out. Alt-Svc is always: it offers HTTP/3 over UDP,
// which the gateway does not carry, and a browser that took it up would race
// QUIC against every request and mark the origin broken.
func (x *exchange) writeHead(w io.Writer, a *rawAnswer, dropped map[string]bool, add ...string) error {
	return a.writeHead(w, func(name, value string) (string, bool) {
		if name == "alt-svc" || dropped[name] {
			return "", false
		}
		if x.swapHost {
			value = x.b.swapBack(value)
		}
		return value, true
	}, add...)
}

func (x *exchange) sniff(contentType string) *sniffer {
	return &sniffer{contentType: contentType, judge: func(head []byte, ct string) {
		if v := x.g.CheckResponse(x.c, x.host, head, ct); v.Flag {
			x.p.reportVerdict(x.c, x.host, v, 0, 0)
		}
	}}
}

// sniffer reads the first headPeek bytes of an answer as they pass, to know a
// program by its magic. It holds nothing back: what it finds is only ever a
// flag.
type sniffer struct {
	contentType string
	judge       func(head []byte, contentType string)
	head        []byte
	done        bool
}

func (s *sniffer) add(p []byte) {
	if s.done {
		return
	}
	s.head = append(s.head, p[:min(len(p), headPeek-len(s.head))]...)
	if len(s.head) == headPeek {
		s.end()
	}
}

func (s *sniffer) end() {
	if !s.done {
		s.done = true
		s.judge(s.head, s.contentType)
	}
}

// countWriter counts what went back to the box, for the traffic rows.
type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.n += int64(n)
	return n, err
}
