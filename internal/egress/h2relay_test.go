package egress

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

// h2End is one end of an HTTP/2 connection played by hand: the box before the
// gateway, or the origin behind it.
type h2End struct {
	t    *testing.T
	conn *tls.Conn
	fr   *http2.Framer
	enc  *hpack.Encoder
	buf  bytes.Buffer
}

func newH2End(t *testing.T, c *tls.Conn) *h2End {
	e := &h2End{t: t, conn: c, fr: http2.NewFramer(c, c)}
	e.fr.ReadMetaHeaders = hpack.NewDecoder(4096, nil)
	e.fr.MaxHeaderListSize = 1 << 20
	e.enc = hpack.NewEncoder(&e.buf)
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	return e
}

// headers sends a header block; kv are names and values in turn.
func (e *h2End) headers(id uint32, end bool, kv ...string) {
	e.buf.Reset()
	for i := 0; i < len(kv); i += 2 {
		_ = e.enc.WriteField(hpack.HeaderField{Name: kv[i], Value: kv[i+1]})
	}
	b := e.buf.Bytes()
	first := b[:min(len(b), 16384)]
	_ = e.fr.WriteHeaders(http2.HeadersFrameParam{StreamID: id, BlockFragment: first, EndStream: end, EndHeaders: len(first) == len(b)})
	for b = b[len(first):]; len(b) > 0; {
		n := min(len(b), 16384)
		_ = e.fr.WriteContinuation(id, n == len(b), b[:n])
		b = b[n:]
	}
}

func (e *h2End) get(id uint32, path string) {
	e.headers(id, true, ":method", "GET", ":authority", "origin.test", ":scheme", "https", ":path", path)
}

func (e *h2End) post(id uint32, path string) {
	e.headers(id, false, ":method", "POST", ":authority", "origin.test", ":scheme", "https", ":path", path)
}

func (e *h2End) data(id uint32, end bool, s string) { _ = e.fr.WriteData(id, end, []byte(s)) }

// next reads up to the next frame that says something: SETTINGS, their
// acknowledgements and (unless asked for) window updates are passed over.
func (e *h2End) next(windows bool) (http2.Frame, error) {
	for {
		f, err := e.fr.ReadFrame()
		if err != nil {
			return nil, err
		}
		switch f := f.(type) {
		case *http2.SettingsFrame:
			if !f.IsAck() {
				_ = e.fr.WriteSettingsAck()
			}
			continue
		case *http2.WindowUpdateFrame:
			if !windows {
				continue
			}
		}
		return f, nil
	}
}

// want reads the next frame and checks it is a T of stream id.
func want[T http2.Frame](e *h2End, id uint32) T {
	e.t.Helper()
	f, err := e.next(false)
	if err != nil {
		e.t.Fatalf("want %T of stream %d: %v", *new(T), id, err)
	}
	out, ok := f.(T)
	if !ok || f.Header().StreamID != id {
		e.t.Fatalf("want %T of stream %d, got %v", *new(T), id, f)
	}
	return out
}

// body reads stream id's answer: its status, its body, and how it ended.
func (e *h2End) body(id uint32) (status, body string, err error) {
	for {
		f, err := e.next(false)
		if err != nil {
			return status, body, err
		}
		if f.Header().StreamID != id {
			continue
		}
		switch f := f.(type) {
		case *http2.MetaHeadersFrame:
			if s := f.PseudoValue("status"); s != "" {
				status = s
			}
			if f.StreamEnded() {
				return status, body, nil
			}
		case *http2.DataFrame:
			body += string(f.Data())
			if n := len(f.Data()); n > 0 {
				_ = e.fr.WriteWindowUpdate(0, uint32(n))
				if !f.StreamEnded() {
					_ = e.fr.WriteWindowUpdate(id, uint32(n))
				}
			}
			if f.StreamEnded() {
				return status, body, nil
			}
		case *http2.RSTStreamFrame:
			return status, body, http2.StreamError{StreamID: id, Code: f.ErrCode}
		}
	}
}

// h2Pair is a box connected through the gateway to an origin, both played by
// the test; serve plays each of the origin's connections.
func h2Pair(t *testing.T, host string, serve func(o *h2End)) *h2End {
	t.Helper()
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	gw, _, _, _ := gatewayTo(t, a, h2Site(t, ca, serve), ModeTLS)
	return h2Handmade(t, gw, host, ca)
}

// h2Site is the address of an origin played by serve.
func h2Site(t *testing.T, ca *CA, serve func(o *h2End)) string {
	t.Helper()
	cfg := &tls.Config{NextProtos: []string{"h2"}, GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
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
				pre := make([]byte, len(http2.ClientPreface))
				if _, err := io.ReadFull(tc, pre); err != nil {
					return
				}
				o := newH2End(t, tc)
				_ = o.fr.WriteSettings()
				serve(o)
			}()
		}
	}()
	return ln.Addr().String()
}

// h2Handmade is a box played by hand, connected to the gateway at gw.
func h2Handmade(t *testing.T, gw, host string, ca *CA) *h2End {
	t.Helper()
	raw, err := net.Dial("tcp", gw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	tc := tls.Client(raw, &tls.Config{ServerName: host, RootCAs: ca.Pool(), NextProtos: []string{"h2"}})
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	box := newH2End(t, tc)
	_, _ = io.WriteString(tc, http2.ClientPreface)
	_ = box.fr.WriteSettings()
	return box
}

// drain reads an origin's connection to its end, so closing it is not a reset.
func (e *h2End) drain() {
	for {
		if _, err := e.fr.ReadFrame(); err != nil {
			var se http2.StreamError
			if !errors.As(err, &se) {
				return
			}
		}
	}
}

// An answer's headers reach the box before any of its body, and every part as
// it comes.
func TestH2AnswerIsNotHeld(t *testing.T) {
	more := make(chan string)
	box := h2Pair(t, "origin.test", func(o *h2End) {
		if _, err := o.next(false); err != nil {
			return
		}
		o.headers(1, false, ":status", "103", "link", "</a.css>; rel=preload")
		o.headers(1, false, ":status", "200", "content-type", "text/event-stream", "alt-svc", `h3=":443"`)
		for m := range more {
			o.data(1, false, m)
		}
		o.headers(1, true, "grpc-status", "0")
		o.drain()
	})
	box.get(1, "/events")
	if h := want[*http2.MetaHeadersFrame](box, 1); h.PseudoValue("status") != "103" {
		t.Fatalf("the early hints came as %v", h.Fields)
	}
	h := want[*http2.MetaHeadersFrame](box, 1)
	if h.PseudoValue("status") != "200" || h.StreamEnded() || len(h.Fields) != 2 {
		t.Fatalf("the headers came as %v", h.Fields)
	}
	for _, m := range []string{"data: one\n\n", "data: two\n\n"} {
		more <- m
		if d := want[*http2.DataFrame](box, 1); string(d.Data()) != m {
			t.Fatalf("%q came as %q", m, d.Data())
		}
	}
	close(more)
	if h := want[*http2.MetaHeadersFrame](box, 1); !h.StreamEnded() || h.Fields[0].Name != "grpc-status" {
		t.Fatalf("the trailers came as %v", h.Fields)
	}
}

// An origin that has answered in full resets the stream to say the rest of the
// upload is not wanted. The answer is the box's all the same: it was thrown
// away, and the page saw an error on a request that had worked.
func TestH2AResetAfterTheAnswerKeepsTheAnswer(t *testing.T) {
	box := h2Pair(t, "origin.test", func(o *h2End) {
		_, _ = o.next(false)
		o.headers(1, false, ":status", "413")
		o.data(1, true, "too large")
		_ = o.fr.WriteRSTStream(1, http2.ErrCodeNo)
		want[*http2.MetaHeadersFrame](o, 3)
		o.headers(3, true, ":status", "204")
		o.drain()
	})
	box.post(1, "/upload")
	if s, b, err := box.body(1); s != "413" || b != "too large" || err != nil {
		t.Fatalf("%s %q %v", s, b, err)
	}
	if r := want[*http2.RSTStreamFrame](box, 1); r.ErrCode != http2.ErrCodeNo {
		t.Fatalf("the upload was ended with %s", r.ErrCode)
	}
	box.data(1, true, "still on its way")
	box.get(3, "/")
	if s, _, err := box.body(3); s != "204" || err != nil {
		t.Fatalf("the next request: %s %v", s, err)
	}
}

// An origin that leaves (as every one does after a while or a thousand
// requests) says so, finishes what it took up and closes. What it finished is
// the box's in full, and what it never took up is handed back as such, for the
// browser to ask again elsewhere without a word to the page.
func TestH2AnOriginThatLeavesLosesNothing(t *testing.T) {
	big := strings.Repeat("x", 60000)
	box := h2Pair(t, "origin.test", func(o *h2End) {
		for id := uint32(1); id <= 5; id += 2 {
			want[*http2.MetaHeadersFrame](o, id)
		}
		_ = o.fr.WriteGoAway(3, http2.ErrCodeNo, nil)
		o.headers(1, false, ":status", "200")
		for i := 0; i < len(big); i += 15000 {
			o.data(1, i+15000 == len(big), big[i:i+15000])
		}
		// 3 gets no answer at all.
		_ = o.conn.CloseWrite()
		o.drain()
	})
	box.get(1, "/1")
	box.get(3, "/3")
	box.get(5, "/5")
	got := map[uint32]int{}
	var last uint32 = 1 << 31
	refused := map[uint32]bool{}
	for {
		f, err := box.next(false)
		if err != nil {
			break
		}
		switch f := f.(type) {
		case *http2.GoAwayFrame:
			last = f.LastStreamID
			if f.ErrCode != http2.ErrCodeNo {
				t.Errorf("told the origin left with %s", f.ErrCode)
			}
		case *http2.DataFrame:
			got[f.StreamID] += len(f.Data())
			if f.StreamEnded() && got[f.StreamID] != len(big) {
				t.Errorf("stream %d ended after %d bytes of %d", f.StreamID, got[f.StreamID], len(big))
			}
		case *http2.RSTStreamFrame:
			if f.ErrCode != http2.ErrCodeRefusedStream {
				t.Errorf("stream %d was reset with %s", f.StreamID, f.ErrCode)
			}
			refused[f.StreamID] = true
		}
	}
	if last != 3 || got[1] != len(big) || !refused[3] {
		t.Fatalf("last %d, %d bytes of 1, refused %v", last, got[1], refused)
	}
}

// An origin that leaves in a huff takes nothing with it either: what it did not
// take up can be asked again whatever its reason, and a browser does so only
// when it is told of none.
func TestH2AnOriginThatLeavesWithAReason(t *testing.T) {
	box := h2Pair(t, "origin.test", func(o *h2End) {
		want[*http2.MetaHeadersFrame](o, 1)
		want[*http2.MetaHeadersFrame](o, 3)
		_ = o.fr.WriteGoAway(1, http2.ErrCodeEnhanceYourCalm, []byte("too_many_pings"))
		o.headers(1, false, ":status", "200")
		o.data(1, true, "one")
		o.drain()
	})
	box.get(1, "/1")
	box.get(3, "/3")
	if g := want[*http2.GoAwayFrame](box, 0); g.ErrCode != http2.ErrCodeNo || g.LastStreamID != 1 {
		t.Fatalf("told %s after stream %d", g.ErrCode, g.LastStreamID)
	}
	if status, body, err := box.body(1); status != "200" || body != "one" || err != nil {
		t.Fatalf("the request it took up: %s %q %v", status, body, err)
	}
}

// A request an origin breaks off with no answer is made once more by the box
// itself, which is asked to only when that does no harm, and only once: then it
// hears what the origin said.
func TestH2ARequestBrokenOffIsMadeAgain(t *testing.T) {
	box := h2Pair(t, "origin.test", func(o *h2End) {
		for id := uint32(1); id <= 7; id += 2 {
			want[*http2.MetaHeadersFrame](o, id)
			if id == 7 {
				o.headers(id, false, ":status", "200")
				o.data(id, false, "part")
			}
			_ = o.fr.WriteRSTStream(id, http2.ErrCodeCancel)
		}
		o.drain()
	})
	box.get(1, "/a")
	if r := want[*http2.RSTStreamFrame](box, 1); r.ErrCode != http2.ErrCodeRefusedStream {
		t.Errorf("the first time: %s", r.ErrCode)
	}
	box.get(3, "/a")
	if r := want[*http2.RSTStreamFrame](box, 3); r.ErrCode != http2.ErrCodeCancel {
		t.Errorf("the second time: %s", r.ErrCode)
	}
	box.post(5, "/b")
	if r := want[*http2.RSTStreamFrame](box, 5); r.ErrCode != http2.ErrCodeCancel {
		t.Errorf("a POST: %s", r.ErrCode)
	}
	box.get(7, "/c")
	want[*http2.MetaHeadersFrame](box, 7)
	want[*http2.DataFrame](box, 7)
	if r := want[*http2.RSTStreamFrame](box, 7); r.ErrCode != http2.ErrCodeCancel {
		t.Errorf("half answered: %s", r.ErrCode)
	}
}

// An answer the origin broke off never passes for a whole one, and a request
// that may have been carried out is not handed back as if it had not.
func TestH2ABrokenAnswerBreaks(t *testing.T) {
	box := h2Pair(t, "origin.test", func(o *h2End) {
		want[*http2.MetaHeadersFrame](o, 1)
		want[*http2.MetaHeadersFrame](o, 3)
		o.headers(1, false, ":status", "200", "content-length", "100")
		o.data(1, false, "part")
	})
	box.get(1, "/1")
	box.post(3, "/3")
	for {
		f, err := box.next(false)
		if err != nil {
			break // the connection ended, as it would have without the gateway
		}
		switch f := f.(type) {
		case *http2.DataFrame:
			if f.StreamEnded() {
				t.Fatal("half an answer was ended as a whole one")
			}
		case *http2.RSTStreamFrame:
			if f.ErrCode == http2.ErrCodeRefusedStream {
				t.Fatalf("stream %d was handed back as never taken up", f.StreamID)
			}
		}
	}
}

// More requests at once than the origin takes wait their turn and are all
// answered, one that is given up on the way holding up none of the others.
func TestH2RequestsWaitForTheOriginsLimit(t *testing.T) {
	open, most := 0, 0
	box := h2Pair(t, "origin.test", func(o *h2End) {
		_ = o.fr.WriteSettings(http2.Setting{ID: http2.SettingMaxConcurrentStreams, Val: 2})
		var todo []uint32
		for {
			f, err := o.next(false)
			if err != nil {
				return
			}
			switch f := f.(type) {
			case *http2.MetaHeadersFrame:
				open++
				most = max(most, open)
				todo = append(todo, f.StreamID)
			case *http2.RSTStreamFrame:
				// One answered already may be reset too: the two crossed.
				if i := slices.Index(todo, f.StreamID); i >= 0 {
					open--
					todo = slices.Delete(todo, i, i+1)
				}
			}
			if len(todo) == 2 || len(todo) > 0 && todo[len(todo)-1] == 41 {
				for _, id := range todo {
					open--
					o.headers(id, true, ":status", "204")
				}
				todo = todo[:0]
			}
		}
	})
	time.Sleep(100 * time.Millisecond) // the limit is known by now
	for id := uint32(1); id <= 41; id += 2 {
		box.get(id, fmt.Sprintf("/%d", id))
	}
	_ = box.fr.WriteRSTStream(5, http2.ErrCodeCancel)
	_ = box.fr.WriteRSTStream(7, http2.ErrCodeCancel)
	done := 0
	for done < 19 {
		f, err := box.next(false)
		if err != nil {
			t.Fatalf("%d answered: %v", done, err)
		}
		if h, ok := f.(*http2.MetaHeadersFrame); ok && h.StreamID != 5 && h.StreamID != 7 {
			done++
		}
	}
	if most > 2 {
		t.Fatalf("the origin had %d at once, over its limit of 2", most)
	}
}

// A request given up while its body is waited for does not hold up those made
// after it.
func TestH2AHeldRequestGivenUp(t *testing.T) {
	box := h2Pair(t, "origin.test", func(o *h2End) {
		want[*http2.MetaHeadersFrame](o, 3)
		o.headers(3, true, ":status", "204")
		o.drain()
	})
	box.post(1, "/held")
	box.get(3, "/")
	_ = box.fr.WriteRSTStream(1, http2.ErrCodeCancel)
	if s, _, err := box.body(3); s != "204" || err != nil {
		t.Fatalf("%s %v", s, err)
	}
}

// What the box gives the gateway to send is what the gateway gives the origin,
// no more and no later: an answer comes as fast as the box takes it, and never
// faster than it can hold.
func TestH2WindowsAreTheBoxs(t *testing.T) {
	const size = 300000
	box := h2Pair(t, "origin.test", func(o *h2End) {
		want[*http2.MetaHeadersFrame](o, 1)
		o.headers(1, false, ":status", "200")
		conn, stream, sent := 65535, 65535, 0
		for sent < size {
			n := min(conn, stream, 16384, size-sent)
			if n == 0 {
				f, err := o.next(true)
				if err != nil {
					o.t.Errorf("after %d of %d: %v", sent, size, err)
					return
				}
				if w, ok := f.(*http2.WindowUpdateFrame); ok {
					if w.Increment != 10000 {
						o.t.Errorf("a window update of %d, the box's were 10000", w.Increment)
					}
					if w.StreamID == 0 {
						conn += int(w.Increment)
					} else {
						stream += int(w.Increment)
					}
				}
				continue
			}
			sent, conn, stream = sent+n, conn-n, stream-n
			o.data(1, sent == size, strings.Repeat("x", n))
		}
		o.drain()
	})
	box.get(1, "/")
	got, given := 0, 0
	for got < size {
		f, err := box.next(false)
		if err != nil {
			t.Fatalf("after %d: %v", got, err)
		}
		if d, ok := f.(*http2.DataFrame); ok {
			got += len(d.Data())
			for ; given+10000 <= got; given += 10000 {
				_ = box.fr.WriteWindowUpdate(0, 10000)
				if !d.StreamEnded() {
					_ = box.fr.WriteWindowUpdate(1, 10000)
				}
			}
		}
	}
}

// A push nobody asked for costs that stream, not the connection, and a ping
// goes the whole way: the box asks it whether the origin is still there.
func TestH2PushIsRefusedAndPingsPass(t *testing.T) {
	box := h2Pair(t, "origin.test", func(o *h2End) {
		want[*http2.MetaHeadersFrame](o, 1)
		o.buf.Reset()
		for _, kv := range [][2]string{{":method", "GET"}, {":authority", "origin.test"}, {":scheme", "https"}, {":path", "/pushed"}} {
			_ = o.enc.WriteField(hpack.HeaderField{Name: kv[0], Value: kv[1]})
		}
		_ = o.fr.WritePushPromise(http2.PushPromiseParam{StreamID: 1, PromiseID: 2, BlockFragment: o.buf.Bytes(), EndHeaders: true})
		o.headers(2, false, ":status", "200")
		o.data(2, true, "pushed")
		for refused, pinged := false, false; !refused || !pinged; {
			f, err := o.next(false)
			if err != nil {
				o.t.Errorf("refused %v, pinged %v: %v", refused, pinged, err)
				return
			}
			switch f := f.(type) {
			case *http2.RSTStreamFrame:
				refused = f.StreamID == 2
			case *http2.PingFrame:
				pinged = true
				_ = o.fr.WritePing(true, f.Data)
			}
		}
		o.headers(1, false, ":status", "200")
		o.data(1, true, "asked for")
		o.drain()
	})
	box.get(1, "/")
	_ = box.fr.WritePing(false, [8]byte{1, 2, 3})
	if p := want[*http2.PingFrame](box, 0); !p.IsAck() || p.Data != [8]byte{1, 2, 3} {
		t.Fatalf("the ping came back as %v", p)
	}
	if s, b, err := box.body(1); s != "200" || b != "asked for" || err != nil {
		t.Fatalf("%s %q %v", s, b, err)
	}
}

// Headers past one frame, both ways, and a reset the origin gives a reason
// for, which the box gets as it is: HTTP_1_1_REQUIRED has a browser ask again
// in HTTP/1.1.
func TestH2LongHeadersAndResetCodes(t *testing.T) {
	long := strings.Repeat("c", 40000)
	box := h2Pair(t, "origin.test", func(o *h2End) {
		h := want[*http2.MetaHeadersFrame](o, 1)
		o.headers(1, true, ":status", "200", "set-cookie", h.Fields[len(h.Fields)-1].Value)
		want[*http2.MetaHeadersFrame](o, 3)
		_ = o.fr.WriteRSTStream(3, http2.ErrCodeHTTP11Required)
		o.drain()
	})
	box.headers(1, true, ":method", "GET", ":authority", "origin.test", ":scheme", "https", ":path", "/", "cookie", long)
	if h := want[*http2.MetaHeadersFrame](box, 1); h.Fields[1].Value != long {
		t.Fatalf("a cookie of %d bytes came back as %d", len(long), len(h.Fields[1].Value))
	}
	box.get(3, "/")
	if r := want[*http2.RSTStreamFrame](box, 3); r.ErrCode != http2.ErrCodeHTTP11Required {
		t.Fatalf("reset with %s", r.ErrCode)
	}
}

// Where a secret goes, an answer that came encoded all the same is decoded and
// read, however long it is and however little the box takes at a time.
func TestH2EncodedAnswersAreReadForSecrets(t *testing.T) {
	plain := strings.Repeat("0123456789abcdef", 20000) + "ghp_REALVALUE1111111111"
	var z bytes.Buffer
	zw := gzip.NewWriter(&z)
	_, _ = io.WriteString(zw, plain)
	_ = zw.Close()
	box := h2Pair(t, "api.github.com", func(o *h2End) {
		h := want[*http2.MetaHeadersFrame](o, 1)
		for _, f := range h.Fields {
			if f.Name == "accept-encoding" {
				o.t.Error("the origin was asked to encode it")
			}
		}
		o.headers(1, false, ":status", "200", "content-encoding", "gzip", "content-length", fmt.Sprint(z.Len()))
		for b := z.Bytes(); len(b) > 0; {
			n := min(len(b), 500)
			o.data(1, n == len(b), string(b[:n]))
			b = b[n:]
		}
		o.drain()
	})
	box.headers(1, true, ":method", "GET", ":authority", "api.github.com", ":scheme", "https", ":path", "/", "accept-encoding", "gzip")
	s, b, err := box.body(1)
	if err != nil || s != "200" || b != strings.Replace(plain, "REALVALUE1111111111", "SURROGATE0000000000", 1) {
		t.Fatalf("%s, %d bytes of %d, %v", s, len(b), len(plain), err)
	}
}

// A box that leaves takes its requests off the origin at once.
func TestH2ABoxThatLeavesEndsItsRequests(t *testing.T) {
	got, gone := make(chan struct{}), make(chan time.Duration, 1)
	box := h2Pair(t, "origin.test", func(o *h2End) {
		want[*http2.MetaHeadersFrame](o, 1)
		close(got)
		begin := time.Now()
		o.drain()
		gone <- time.Since(begin)
	})
	box.get(1, "/")
	<-got
	box.conn.Close()
	if d := <-gone; d > 4*time.Second {
		t.Fatalf("the origin kept the connection %s", d)
	}
}

// Everything a browser does to a page at once, and the pages it gives up
// halfway: answers of every size, uploads, cancellations, on a handful of
// connections whose origin goes away every so often. Nothing may come back
// wrong, nothing may hang, and no connection may break.
func TestH2UnderABrowsersLoad(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	srv, _ := h2Origin(t, ca, func(w http.ResponseWriter, r *http.Request) {
		var n int
		_, _ = fmt.Sscanf(r.URL.Path, "/%d", &n)
		if r.Method == http.MethodPost && n%3 == 0 {
			w.WriteHeader(http.StatusRequestEntityTooLarge) // without reading it
			return
		}
		if r.Method == http.MethodPost {
			got, err := io.Copy(io.Discard, r.Body)
			if err != nil {
				return
			}
			n = int(got)
		}
		if rand.IntN(40) == 0 {
			w.Header().Set("Connection", "close") // a GOAWAY
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		for left := n; left > 0; {
			k, err := w.Write(make([]byte, min(left, 1+rand.IntN(20000))))
			if err != nil {
				return
			}
			left -= k
			if rand.IntN(4) == 0 {
				_ = http.NewResponseController(w).Flush()
			}
		}
	})
	gw, _, _, _ := gatewayTo(t, a, srv.Listener.Addr().String(), ModeTLS)
	client, _ := h2Client(gw, ca)
	client.Timeout = 30 * time.Second
	var wg sync.WaitGroup
	slots := make(chan struct{}, 24)
	for i := range 400 {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			n := []int{0, 10, 3000, 70000, 600000}[rand.IntN(5)] + i
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			quit := rand.IntN(5) == 0
			if quit {
				time.AfterFunc(time.Duration(rand.IntN(8))*time.Millisecond, cancel)
			}
			method, body := http.MethodGet, io.Reader(nil)
			early := false
			if i%4 == 0 {
				method, body, early = http.MethodPost, bytes.NewReader(make([]byte, n)), n%3 == 0
			}
			req, _ := http.NewRequestWithContext(ctx, method, fmt.Sprintf("https://origin.test/%d", n), body)
			resp, err := client.Do(req)
			if err != nil {
				if !quit {
					t.Errorf("%s of %d: %v", method, n, err)
				}
				return
			}
			got, err := io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if quit {
				return
			}
			if early {
				n = 0
			}
			if err != nil || int(got) != n {
				t.Errorf("%s of %d: got %d, %v", method, n, got, err)
			}
		}()
	}
	wg.Wait()
}
