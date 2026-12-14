package egress

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/gzip"
	"github.com/klauspost/compress/zstd"
	"golang.org/x/net/http2"
)

// What one connection may have the gateway hold, and that nothing held there
// ever comes to hold the connection itself.

// windowed is a box that keeps to the windows it is given, as clients do: it
// reads all the time and sends a body only as far as it may.
type windowed struct {
	*h2End
	wmu sync.Mutex // a frame is written whole

	mu      sync.Mutex
	cond    *sync.Cond
	conn    int64
	init    int64
	streams map[uint32]int64
	resets  map[uint32]http2.ErrCode
	status  map[uint32]string
	over    map[uint32]bool
	err     error
}

func newWindowed(e *h2End) *windowed {
	w := &windowed{h2End: e, conn: h2DefaultWindow, init: h2DefaultWindow, streams: map[uint32]int64{}, resets: map[uint32]http2.ErrCode{},
		status: map[uint32]string{}, over: map[uint32]bool{}}
	w.cond = sync.NewCond(&w.mu)
	// The gateway's own SETTINGS come first, and say how far a body may go.
	if f, err := e.fr.ReadFrame(); err != nil {
		e.t.Fatal(err)
	} else if sf, ok := f.(*http2.SettingsFrame); ok {
		w.settings(sf)
	}
	_ = e.fr.WriteSettingsAck()
	go w.read()
	return w
}

func (w *windowed) settings(f *http2.SettingsFrame) {
	if v, ok := f.Value(http2.SettingInitialWindowSize); ok {
		w.init = int64(v)
	}
}

func (w *windowed) read() {
	for {
		f, err := w.fr.ReadFrame()
		w.mu.Lock()
		if err != nil {
			w.err = err
			w.cond.Broadcast()
			w.mu.Unlock()
			return
		}
		id := f.Header().StreamID
		ack := uint32(0)
		switch f := f.(type) {
		case *http2.SettingsFrame:
			if !f.IsAck() {
				w.settings(f)
			}
		case *http2.WindowUpdateFrame:
			if id == 0 {
				w.conn += int64(f.Increment)
			} else {
				w.streams[id] += int64(f.Increment)
			}
		case *http2.RSTStreamFrame:
			w.resets[id] = f.ErrCode
		case *http2.MetaHeadersFrame:
			w.status[id] = f.PseudoValue("status")
			w.over[id] = f.StreamEnded()
		case *http2.DataFrame:
			w.over[id] = f.StreamEnded()
			ack = uint32(len(f.Data()))
		}
		w.cond.Broadcast()
		w.mu.Unlock()
		if ack > 0 {
			w.wmu.Lock()
			_ = w.fr.WriteWindowUpdate(0, ack)
			w.wmu.Unlock()
		}
	}
}

// open begins a request with a body to come.
func (w *windowed) open(id uint32, kv ...string) {
	w.mu.Lock()
	w.streams[id] = w.init
	w.mu.Unlock()
	w.wmu.Lock()
	defer w.wmu.Unlock()
	w.headers(id, false, append([]string{":method", "POST", ":authority", "origin.test", ":scheme", "https", ":path", "/"}, kv...)...)
}

// send sends a body, as fast as the windows go, for as long as within, and says
// how much of it went. A stream that is over takes no more.
func (w *windowed) send(id uint32, body string, end bool, within time.Duration) int {
	late := false
	t := time.AfterFunc(within, func() { w.mu.Lock(); late = true; w.cond.Broadcast(); w.mu.Unlock() })
	defer t.Stop()
	sent := 0
	for len(body) > 0 {
		w.mu.Lock()
		for min(w.conn, w.streams[id]) <= 0 && !late && w.err == nil && !w.done(id) {
			w.cond.Wait()
		}
		n := int(min(w.conn, w.streams[id], int64(len(body)), 16384))
		if n <= 0 || w.err != nil || w.done(id) {
			w.mu.Unlock()
			return sent
		}
		w.conn -= int64(n)
		w.streams[id] -= int64(n)
		w.mu.Unlock()
		w.wmu.Lock()
		w.data(id, end && n == len(body), body[:n])
		w.wmu.Unlock()
		sent += n
		body = body[n:]
	}
	return sent
}

func (w *windowed) done(id uint32) bool { _, reset := w.resets[id]; return reset || w.over[id] }

// until waits for something the reader learns.
func (w *windowed) until(what string, ok func() bool) {
	w.t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	t := time.AfterFunc(8*time.Second, func() { w.mu.Lock(); w.cond.Broadcast(); w.mu.Unlock() })
	defer t.Stop()
	w.mu.Lock()
	defer w.mu.Unlock()
	for !ok() {
		if w.err != nil || time.Now().After(deadline) {
			w.t.Fatalf("%s did not come (%v)", what, w.err)
		}
		w.cond.Wait()
	}
}

// A box names the windows, so they bound nothing: one that asks for a large
// answer with every window open and does not read has the origin wait, not the
// gateway hold it. Once it reads, all of it comes.
func TestH2AnAnswerNobodyReadsIsNotHeld(t *testing.T) {
	const size = 96 << 20
	var mu sync.Mutex
	wrote := 0
	box := h2Pair(t, "origin.test", func(o *h2End) {
		want[*http2.MetaHeadersFrame](o, 1)
		_ = o.conn.SetDeadline(time.Now().Add(time.Minute))
		go o.drain()
		o.headers(1, false, ":status", "200")
		part := strings.Repeat("x", 16384)
		for n := 0; n < size; n += len(part) {
			o.data(1, n+len(part) == size, part)
			mu.Lock()
			wrote = n + len(part)
			mu.Unlock()
		}
	})
	_ = box.conn.SetDeadline(time.Now().Add(time.Minute))
	_ = box.fr.WriteSettings(http2.Setting{ID: http2.SettingInitialWindowSize, Val: 1 << 30})
	_ = box.fr.WriteWindowUpdate(0, 1<<30)
	box.get(1, "/")
	last := -1
	for now := 0; now != last; {
		time.Sleep(300 * time.Millisecond)
		last = now
		mu.Lock()
		now = wrote
		mu.Unlock()
	}
	// What the sockets' own buffers take comes on top of the gateway's.
	if last == 0 || last > size/2 {
		t.Fatalf("the origin sent %d of %d bytes to a box that reads none", last, size)
	}
	got := 0
	for got < size {
		f, err := box.next(false)
		if err != nil {
			t.Fatalf("after %d bytes: %v", got, err)
		}
		if d, ok := f.(*http2.DataFrame); ok {
			got += len(d.Data())
		}
	}
}

// An end that has the gateway answer it and reads none of the answers is cut
// off, not kept in memory.
func TestH2AFloodIsCutOff(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	s := newH2Side(a, a, h2QueueMax)
	done := make(chan error, 1)
	go func() { done <- s.run() }()
	// Some go into the writer's buffer before it notices that nobody reads.
	for range 2 * h2Controls {
		s.ping(true, [8]byte{})
	}
	select {
	case err := <-done:
		if err != errFlood {
			t.Fatalf("it ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it goes on")
	}

	box := h2Pair(t, "origin.test", func(o *h2End) { o.drain() })
	var err error
	for i := 0; i < 20_000_000 && err == nil; i++ {
		err = box.fr.WriteSettings()
	}
	if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("a box that only sends SETTINGS: %v", err)
	}
}

// Requests that wait for their turn are held only so far: past it they are
// handed back for the box to make again.
func TestH2HeadersThatWaitAreBounded(t *testing.T) {
	box := h2Pair(t, "origin.test", func(o *h2End) {
		_ = o.fr.WriteSettings(http2.Setting{ID: http2.SettingMaxConcurrentStreams, Val: 0})
		o.drain()
	})
	// Once the gateway passed the origin's limit on.
	for {
		f, err := box.fr.ReadFrame()
		if err != nil {
			t.Fatal(err)
		}
		if sf, ok := f.(*http2.SettingsFrame); ok {
			if v, ok := sf.Value(http2.SettingMaxConcurrentStreams); ok && v == 0 {
				break
			}
		}
	}
	// A thousand of these would be a gigabyte.
	long := strings.Repeat("~", 800<<10)
	for i := range uint32(8) {
		box.headers(2*i+1, true, ":method", "GET", ":authority", "origin.test", ":scheme", "https", ":path", "/", "x-long", long)
	}
	for id := uint32(11); id <= 15; id += 2 {
		if f := want[*http2.RSTStreamFrame](box, id); f.ErrCode != http2.ErrCodeRefusedStream {
			t.Fatalf("stream %d: %s", id, f.ErrCode)
		}
	}
}

// What a body cost in small frames is not a slice each.
func TestPartsAreJoined(t *testing.T) {
	var q [][]byte
	for range 100_000 {
		q = addPart(q, []byte{'x'})
	}
	if len(q) > 100_000/h2Frame+1 {
		t.Fatalf("%d parts", len(q))
	}
}

// Uploads whose turn at the origin has not come hold none of the connection
// back: the one it is waiting for may need it to end.
func TestH2UploadsThatWaitHoldNobodyUp(t *testing.T) {
	const size = 600 << 10
	done := make(chan int, 1)
	began := make(chan struct{})
	box := h2Pair(t, "origin.test", func(o *h2End) {
		_ = o.fr.WriteSettings(http2.Setting{ID: http2.SettingMaxConcurrentStreams, Val: 1})
		n := 0
		for {
			f, err := o.next(false)
			if err != nil {
				return
			}
			switch f := f.(type) {
			case *http2.MetaHeadersFrame:
				if f.StreamID == 1 {
					close(began)
				}
			case *http2.DataFrame:
				if f.StreamID != 1 {
					o.t.Errorf("stream %d went out past the origin's limit", f.StreamID)
				}
				n += len(f.Data())
				_ = o.fr.WriteWindowUpdate(0, uint32(len(f.Data())))
				if f.StreamEnded() {
					done <- n
				} else {
					_ = o.fr.WriteWindowUpdate(1, uint32(len(f.Data())))
				}
			}
		}
	})
	w := newWindowed(box)
	w.open(1)
	w.send(1, "x", false, time.Second)
	<-began
	// More than the connection's whole window.
	for i := range uint32(24) {
		id := 2*i + 3
		w.open(id)
		w.send(id, strings.Repeat("y", h2StreamWindow), false, 200*time.Millisecond)
	}
	if n := w.send(1, strings.Repeat("x", size-1), true, 5*time.Second); n != size-1 {
		t.Fatalf("the upload whose turn it is sent %d of %d bytes", n, size-1)
	}
	select {
	case n := <-done:
		if n != size {
			t.Fatalf("the origin got %d of %d", n, size)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the origin did not get the whole upload")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for id, code := range w.resets {
		if code != http2.ErrCodeRefusedStream {
			t.Errorf("stream %d was ended with %s", id, code)
		}
	}
}

// Uploads the filter stops leave the connection as it was.
func TestH2BlockedUploadsGiveTheWindowBack(t *testing.T) {
	box := h2Pair(t, "origin.test", func(o *h2End) {
		for {
			f, err := o.next(false)
			if err != nil {
				return
			}
			if d, ok := f.(*http2.DataFrame); ok && len(d.Data()) > 0 {
				_ = o.fr.WriteWindowUpdate(0, uint32(len(d.Data())))
				_ = o.fr.WriteWindowUpdate(d.StreamID, uint32(len(d.Data())))
			}
		}
	})
	w := newWindowed(box)
	// The stand-in turns up past what the verdict waits for.
	body := strings.Repeat("z", 100<<10) + "ghp_SURROGATE0000000000" + strings.Repeat("z", 100<<10)
	for i := range uint32(60) {
		id := 2*i + 1
		w.open(id)
		w.send(id, body, true, 5*time.Second)
		w.until(fmt.Sprintf("the answer to upload %d", id), func() bool { return w.done(id) })
		w.mu.Lock()
		status := w.status[id]
		w.mu.Unlock()
		if status != "403" {
			t.Fatalf("upload %d: %q", id, status)
		}
	}
	w.until("the window", func() bool { return w.conn >= h2ShareMax*3/4 })
}

// An answer that is decoded on the way is taken from the origin as the decoder
// reads it. A large block gives nothing until all of it is there, and an origin
// whose window waited for that had none left to send it in: the answer hung,
// and every other on the connection with it.
func TestH2DecodingNeverStopsTheOrigin(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	plain := make([]byte, 700<<10)
	_, _ = rand.Read(plain)
	encode := map[string]func() []byte{
		"zstd": func() []byte {
			e, _ := zstd.NewWriter(nil)
			return e.EncodeAll(plain, nil)
		},
		"gzip": func() []byte {
			var b bytes.Buffer
			z := gzip.NewWriter(&b)
			_, _ = z.Write(plain)
			z.Close()
			return b.Bytes()
		},
		"br": func() []byte {
			var b bytes.Buffer
			z := brotli.NewWriter(&b)
			_, _ = z.Write(plain)
			z.Close()
			return b.Bytes()
		},
	}
	coded := map[string][]byte{}
	for name, f := range encode {
		coded[name] = f()
	}
	srv, _ := h2Origin(t, ca, func(w http.ResponseWriter, r *http.Request) {
		enc := r.URL.Path[1:]
		w.Header().Set("Content-Encoding", enc)
		_, _ = w.Write(coded[enc])
	})
	gw, _, _, _ := gatewayTo(t, a, srv.Listener.Addr().String(), ModeTLS)
	for _, encs := range [][]string{{"zstd"}, {"gzip", "gzip"}, {"br", "zstd", "gzip"}} {
		// Windows as small as they come, and no more given than was read.
		box := h2Handmade(t, gw, "api.github.com", ca)
		want := map[uint32][]byte{}
		for i, enc := range encs {
			id := uint32(2*i + 1)
			box.headers(id, true, ":method", "GET", ":authority", "api.github.com", ":scheme", "https", ":path", "/"+enc)
			want[id] = nil
		}
		// One more is given up halfway, its bytes still on their way.
		box.headers(21, true, ":method", "GET", ":authority", "api.github.com", ":scheme", "https", ":path", "/zstd")
		_ = box.fr.WriteRSTStream(21, http2.ErrCodeCancel)
		for left := len(want); left > 0; {
			f, err := box.next(false)
			if err != nil {
				t.Fatalf("%v: %v", encs, err)
			}
			d, ok := f.(*http2.DataFrame)
			if !ok {
				continue
			}
			if n := uint32(len(d.Data())); n > 0 {
				_ = box.fr.WriteWindowUpdate(0, n)
				if !d.StreamEnded() {
					_ = box.fr.WriteWindowUpdate(d.StreamID, n)
				}
			}
			if want[d.StreamID] = append(want[d.StreamID], d.Data()...); d.StreamEnded() && d.StreamID != 21 {
				if left--; !bytes.Equal(want[d.StreamID], plain) {
					t.Fatalf("%v: stream %d came back changed, %d bytes of %d", encs, d.StreamID, len(want[d.StreamID]), len(plain))
				}
			}
		}
		box.conn.Close()
	}
}

// An encoding has an end of its own, which the decoder may meet before the
// origin says the answer is over. The request is done with when both have.
func TestH2ADecodedAnswerIsDoneWith(t *testing.T) {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, _ = io.WriteString(zw, "whole")
	zw.Close()
	taken := make(chan struct{})
	box := h2Pair(t, "api.github.com", func(o *h2End) {
		_ = o.fr.WriteSettings(http2.Setting{ID: http2.SettingMaxConcurrentStreams, Val: 1})
		for id := uint32(1); id <= 5; id += 2 {
			want[*http2.MetaHeadersFrame](o, id)
			o.headers(id, false, ":status", "200", "content-encoding", "deflate")
			o.data(id, false, z.String())
			<-taken
			o.data(id, true, "")
		}
		o.drain()
	})
	for id := uint32(1); id <= 5; id += 2 {
		box.headers(id, true, ":method", "GET", ":authority", "api.github.com", ":scheme", "https", ":path", "/")
		if s, b, err := box.body(id); s != "200" || b != "whole" || err != nil {
			t.Fatalf("answer %d: %s %q %v", id, s, b, err)
		}
		taken <- struct{}{}
	}
}

// A request no intermediary may pass on is turned down on its stream, and the
// connection goes on.
func TestH2MalformedRequestsGoNoFurther(t *testing.T) {
	box := h2Pair(t, "origin.test", func(o *h2End) {
		for {
			f, err := o.next(false)
			if err != nil {
				return
			}
			if h, ok := f.(*http2.MetaHeadersFrame); ok {
				if h.StreamID != 101 {
					o.t.Errorf("stream %d reached the origin", h.StreamID)
				}
				o.headers(h.StreamID, true, ":status", "204")
			}
		}
	})
	id := uint32(1)
	for _, kv := range [][2]string{{"x-a", "b\r\nhost: evil.example"}, {"x-a", "b\x00"}, {"X-Upper", "b"}, {"x a", "b"}, {"x:a", "b"}, {"", "b"}} {
		box.headers(id, true, ":method", "GET", ":authority", "origin.test", ":scheme", "https", ":path", "/", kv[0], kv[1])
		if f := want[*http2.RSTStreamFrame](box, id); f.ErrCode != http2.ErrCodeProtocol {
			t.Errorf("%q: %s", kv, f.ErrCode)
		}
		id += 2
	}
	box.get(101, "/")
	if s, _, err := box.body(101); s != "204" || err != nil {
		t.Fatalf("the next request: %s, %v", s, err)
	}
}

// What a request says of its length is not what the upload budget goes by when
// more was sent.
func TestH2BudgetGoesByWhatWasSent(t *testing.T) {
	a := testApply(t)
	s, _ := NewState(a)
	s.budget = 1 << 20
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	addr := h2Site(t, ca, func(o *h2End) {
		_ = o.fr.WriteSettings(http2.Setting{ID: http2.SettingInitialWindowSize, Val: 1 << 30})
		_ = o.fr.WriteWindowUpdate(0, 1<<30)
		o.drain()
	})
	g := NewGuard(s, nil, NewReporter(nil))
	g.Resolve = noResolve
	log := &eventLog{}
	b1 := s.Client(netip.MustParseAddr("10.213.1.1"))
	p := &Proxy{Client: func(_, _ netip.Addr) *Client { return b1 }, Guard: func() *Guard { return g }, Roots: ca.Pool(), report: log.report,
		Dial: func(context.Context, string, string) (net.Conn, error) {
			return net.Dial("tcp", addr)
		}}
	w := newWindowed(h2Handmade(t, serveProxy(t, p, ModeTLS), "origin.test", ca))
	w.open(1, "content-length", "10")
	w.send(1, strings.Repeat("x", 3<<20), true, 5*time.Second)
	waitFor(t, "the flag", func() bool { return log.has("upload_budget origin.test") })
}

// Everything at once on one connection: large answers plain and encoded,
// uploads that come back, some given up by the box, some broken off by the
// origin, some stopped by the filter. What is left whole comes whole, and when
// the last is done the connection still has room for one more of each.
func TestH2ManyAtOnce(t *testing.T) {
	a := testApply(t)
	a.Bots[0].Surrogates[0].Body = true
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	const surrogate, value = "ghp_SURROGATE0000000000", "ghp_REALVALUE1111111111"
	plain := make([]byte, 300<<10)
	_, _ = rand.Read(plain)
	copy(plain[150<<10:], value)
	seen := bytes.ReplaceAll(plain, []byte(value), []byte(surrogate))
	var gz, zs bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write(plain)
	zw.Close()
	e, _ := zstd.NewWriter(&zs)
	_, _ = e.Write(plain)
	e.Close()
	srv, _ := h2Origin(t, ca, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/plain":
			_, _ = w.Write(plain)
		case "/gzip":
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(gz.Bytes())
		case "/zstd":
			w.Header().Set("Content-Encoding", "zstd")
			_, _ = w.Write(zs.Bytes())
		case "/echo":
			_, _ = io.Copy(w, r.Body)
		case "/early":
			w.WriteHeader(http.StatusTeapot)
		case "/break":
			_, _ = w.Write(plain[:100<<10])
			panic(http.ErrAbortHandler)
		}
	})
	for _, host := range []string{"api.github.com", "origin.test"} {
		gw, _, _, dials := gatewayTo(t, a, srv.Listener.Addr().String(), ModeTLS)
		tr := &http2.Transport{DisableCompression: true, StrictMaxConcurrentStreams: true, DialTLSContext: func(ctx context.Context, _, _ string, _ *tls.Config) (net.Conn, error) {
			raw, err := net.Dial("tcp", gw)
			if err != nil {
				return nil, err
			}
			c := tls.Client(raw, &tls.Config{ServerName: host, RootCAs: ca.Pool(), NextProtos: []string{"h2"}})
			return c, c.HandshakeContext(ctx)
		}}
		back := seen
		if host == "origin.test" {
			back = plain // no secret is at home there, so nothing is read for one
		}
		do := func(kind string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			method, path, body := "GET", "/"+kind, []byte(nil)
			switch kind {
			case "echo", "early":
				method, body = "POST", seen
				if host == "origin.test" {
					body = bytes.ReplaceAll(seen, []byte(surrogate), []byte("a word of the same size"))
				}
			case "leak":
				method, path, body = "POST", "/echo", seen
			case "left":
				path = "/plain"
			}
			var rd io.Reader
			if body != nil {
				rd = bytes.NewReader(body)
			}
			req, _ := http.NewRequestWithContext(ctx, method, "https://"+host+path, rd)
			resp, err := tr.RoundTrip(req)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if kind == "left" {
				_, err := io.ReadFull(resp.Body, make([]byte, 20<<10))
				return err
			}
			got, err := io.ReadAll(resp.Body)
			want := back
			switch kind {
			case "echo":
				want = body
			case "early":
				if resp.StatusCode != http.StatusTeapot {
					return fmt.Errorf("status %d", resp.StatusCode)
				}
				return err
			case "break":
				if err == nil {
					return errors.New("half an answer came as a whole one")
				}
				return nil
			case "leak":
				// Where the secret is not at home the filter answers, or breaks
				// off what the origin already began to.
				if host == "origin.test" {
					if err == nil && resp.StatusCode != http.StatusForbidden {
						return fmt.Errorf("a stand-in left, status %d", resp.StatusCode)
					}
					return nil
				}
				want = body
			case "gzip", "zstd":
				if host == "origin.test" {
					want = map[string][]byte{"gzip": gz.Bytes(), "zstd": zs.Bytes()}[kind]
				}
			}
			if err != nil || resp.StatusCode != 200 || !bytes.Equal(got, want) {
				return fmt.Errorf("status %d, %d bytes of %d, %v", resp.StatusCode, len(got), len(want), err)
			}
			return nil
		}
		kinds := []string{"plain", "gzip", "zstd", "echo", "early", "break", "leak", "left"}
		var wg sync.WaitGroup
		for i := range 48 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range 12 {
					k := kinds[(i*5+j*3)%len(kinds)]
					if err := do(k); err != nil {
						t.Errorf("%s: %s: %v", host, k, err)
					}
				}
			}()
		}
		wg.Wait()
		for _, k := range kinds {
			if err := do(k); err != nil {
				t.Errorf("%s: %s once all was done: %v", host, k, err)
			}
		}
		if n := dials.Load(); n != 1 {
			t.Errorf("%s: %d connections to the origin, want the one", host, n)
		}
	}
}
