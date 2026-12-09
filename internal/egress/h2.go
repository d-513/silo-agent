package egress

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

// The HTTP/2 relay. A box that speaks HTTP/2 to an origin that does gets one
// origin connection of its own, and every frame that shapes how a client
// looks is the box's: its SETTINGS in its order (push turned off, since pushes
// are not relayed), its first connection WINDOW_UPDATE, its PRIORITY frames,
// its stream ids, and each request's header fields, pseudo-headers first, in
// its order and case. What the gateway changes is only what it must: a
// surrogate swapped, Accept-Encoding dropped where an answer is read for a
// real value, and the HPACK encoding (its own table on each side). Requests
// are judged one by one as on HTTP/1.1; flow control ends at the gateway on
// each side, the box's windows offered to the origin as the box's own.
const (
	// h2StreamWindow and h2ConnWindow are what the box may send the gateway
	// ahead of being read, per stream and in all.
	h2StreamWindow = 256 << 10
	h2ConnWindow   = 4 << 20
	// h2MaxStreams caps the streams a box opens at once on one connection.
	h2MaxStreams = 100
	// h2HeadWait is how long a request's body is waited for before its
	// verdict is made on what came: a streamed upload (a WebSocket over
	// HTTP/2, gRPC) may send nothing more for a long time.
	h2HeadWait = 300 * time.Millisecond
	// h2MaxHeaderList bounds one request's headers from the box.
	h2MaxHeaderList = 1 << 20
	// h2UpdateAt is how much is read before the sender is given it back.
	h2UpdateAt = 16 << 10
	// h2IdleTimeout ends a connection with no stream open for this long,
	// longer than origins keep one, so the origin usually ends it first.
	h2IdleTimeout = 5 * time.Minute

	h2DefaultWindow = 65535
	h2DefaultFrame  = 16384
	h2DefaultTable  = 4096
)

var errStreamGone = errors.New("the stream was reset")

// h2side is one end the relay speaks to: its framer, and one writer that
// sends what was queued in order, so a reader never waits on a write.
type h2side struct {
	conn   net.Conn
	fr     *http2.Framer
	bw     *bufio.Writer
	enc    *hpack.Encoder
	encBuf bytes.Buffer
	// maxFrame is the peer's MAX_FRAME_SIZE: the largest frame sent there.
	maxFrame atomic.Uint32

	mu     sync.Mutex
	cond   *sync.Cond
	queue  []func() error
	closed bool
	done   chan struct{}
}

func newH2Side(conn net.Conn, r io.Reader) *h2side {
	s := &h2side{conn: conn, bw: bufio.NewWriterSize(conn, 32<<10), done: make(chan struct{})}
	s.fr = http2.NewFramer(s.bw, r)
	s.enc = hpack.NewEncoder(&s.encBuf)
	s.maxFrame.Store(h2DefaultFrame)
	s.cond = sync.NewCond(&s.mu)
	return s
}

// send queues a write. Writes run in the order they were queued, on the
// side's writer only (the HPACK encoder is the writer's).
func (s *h2side) send(f func() error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.queue = append(s.queue, f)
	s.cond.Signal()
}

// close takes no more writes; what is queued is still written.
func (s *h2side) close() {
	s.mu.Lock()
	s.closed = true
	s.cond.Broadcast()
	s.mu.Unlock()
}

func (s *h2side) run() error {
	defer close(s.done)
	for {
		s.mu.Lock()
		for len(s.queue) == 0 && !s.closed {
			s.cond.Wait()
		}
		q := s.queue
		s.queue = nil
		closed := s.closed
		s.mu.Unlock()
		for _, f := range q {
			if err := f(); err != nil {
				return err
			}
		}
		if err := s.bw.Flush(); err != nil {
			return err
		}
		if closed && len(q) == 0 {
			return nil
		}
	}
}

// writeHeaders encodes fields and writes them as HEADERS and as many
// CONTINUATION frames as the peer's frame size needs.
func (s *h2side) writeHeaders(id uint32, fields []hpack.HeaderField, end bool, prio *http2.PriorityParam) error {
	s.encBuf.Reset()
	for _, f := range fields {
		if err := s.enc.WriteField(f); err != nil {
			return err
		}
	}
	block := append([]byte(nil), s.encBuf.Bytes()...)
	max := int(s.maxFrame.Load())
	first := max
	if prio != nil {
		first -= 5
	}
	frag := block
	if len(frag) > first {
		frag = block[:first]
	}
	block = block[len(frag):]
	p := http2.HeadersFrameParam{StreamID: id, BlockFragment: frag, EndStream: end, EndHeaders: len(block) == 0}
	if prio != nil {
		p.Priority = *prio
	}
	if err := s.fr.WriteHeaders(p); err != nil {
		return err
	}
	for len(block) > 0 {
		n := min(len(block), max)
		if err := s.fr.WriteContinuation(id, n == len(block), block[:n]); err != nil {
			return err
		}
		block = block[n:]
	}
	return nil
}

// flowBuf holds one direction of a stream's body between the reader that got
// it and the goroutine that passes it on. It never blocks a write: flow
// control bounds what a peer may send ahead.
type flowBuf struct {
	mu       sync.Mutex
	cond     *sync.Cond
	chunks   [][]byte
	n        int
	err      error
	trailers []hpack.HeaderField
	timedOut bool
	discard  bool
	// consumed is told how much was read off, and how much is still held.
	consumed func(n, left int)
}

func newFlowBuf(consumed func(n, left int)) *flowBuf {
	b := &flowBuf{consumed: consumed}
	b.cond = sync.NewCond(&b.mu)
	return b
}

func (b *flowBuf) write(p []byte) {
	b.mu.Lock()
	if b.discard || b.err != nil {
		b.mu.Unlock()
		b.consumed(len(p), 0)
		return
	}
	b.chunks = append(b.chunks, append([]byte(nil), p...))
	b.n += len(p)
	b.cond.Signal()
	b.mu.Unlock()
}

// finish ends the body: io.EOF (with the trailers, if any) or why it broke.
func (b *flowBuf) finish(err error, trailers []hpack.HeaderField) {
	b.mu.Lock()
	if b.err == nil {
		b.err, b.trailers = err, trailers
	}
	b.cond.Broadcast()
	b.mu.Unlock()
}

// drop ends the body, gives back what it held, and drops what comes later.
func (b *flowBuf) drop() {
	b.mu.Lock()
	n := b.n
	b.chunks, b.n, b.discard = nil, 0, true
	if b.err == nil {
		b.err = errStreamGone
	}
	b.cond.Broadcast()
	b.mu.Unlock()
	if n > 0 {
		b.consumed(n, 0)
	}
}

func (b *flowBuf) take(p []byte) int {
	k := 0
	for k < len(p) && len(b.chunks) > 0 {
		c := copy(p[k:], b.chunks[0])
		k += c
		if c == len(b.chunks[0]) {
			b.chunks = b.chunks[1:]
		} else {
			b.chunks[0] = b.chunks[0][c:]
		}
	}
	b.n -= k
	return k
}

func (b *flowBuf) Read(p []byte) (int, error) {
	b.mu.Lock()
	for b.n == 0 && b.err == nil {
		b.cond.Wait()
	}
	if b.n == 0 {
		err := b.err
		b.mu.Unlock()
		return 0, err
	}
	k := b.take(p)
	left := b.n
	var err error
	if left == 0 && b.err == io.EOF {
		// The body's end comes with its last bytes, so the last DATA frame
		// carries END_STREAM as the client's did.
		err = io.EOF
	}
	b.mu.Unlock()
	b.consumed(k, left)
	return k, err
}

// head reads up to max bytes for the verdict: what has come by when max is
// held, the body ends, or wait has passed. ended reports that it is the whole
// body.
func (b *flowBuf) head(max int, wait time.Duration) (head []byte, ended bool) {
	t := time.AfterFunc(wait, func() {
		b.mu.Lock()
		b.timedOut = true
		b.cond.Broadcast()
		b.mu.Unlock()
	})
	defer t.Stop()
	b.mu.Lock()
	for b.n < max && b.err == nil && !b.timedOut {
		b.cond.Wait()
	}
	out := make([]byte, min(b.n, max))
	k := b.take(out)
	left := b.n
	ended = left == 0 && b.err == io.EOF
	b.mu.Unlock()
	if k > 0 {
		b.consumed(k, left)
	}
	return out[:k], ended
}

func (b *flowBuf) trailerFields() []hpack.HeaderField {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.trailers
}

// h2stream is one request and its answer.
type h2stream struct {
	id  uint32
	seq uint64
	// up is the request body (box to origin), down the answer's.
	up, down *flowBuf
	// boxSend and orSend are what may still be sent on it to the box and to
	// the origin; boxRecv and orRecv what each may still send the gateway.
	boxSend, orSend int64
	boxRecv, orRecv int64
	// pendBox and pendOr are read and not yet given back.
	pendBox, pendOr int64

	method   string
	swapHost bool
	verdict  string

	opened   bool // its HEADERS went to the origin
	answered bool // the box has its answer's headers
	boxEnded bool // the box ended its side
	orEnded  bool // the origin ended its side
	respSeen bool // the origin's final headers came
	dead     bool // reset
	upDone   bool
	downDone bool
	finished bool
	upN      int64
	downN    int64
}

type h2relay struct {
	p    *Proxy
	ctx  context.Context
	g    *Guard
	c    *Client
	host string
	port int
	box  *h2side
	or   *h2side

	mu      sync.Mutex
	cond    *sync.Cond
	streams map[uint32]*h2stream
	// seqNext numbers streams as the box opens them, and seqTurn is the one
	// whose HEADERS may go to the origin next: they go in the box's order,
	// or the origin would take an earlier id as closed.
	seqNext, seqTurn uint64
	lastBoxID        uint32
	open             int    // streams opened to the origin and not yet done
	orMax            uint32 // the origin's MAX_CONCURRENT_STREAMS
	// Connection windows: what may be sent to each, and what each may send.
	boxSend, orSend int64
	boxRecv, orRecv int64
	pendBox, pendOr int64
	// Initial stream windows: what a new stream may send the box and the
	// origin (their INITIAL_WINDOW_SIZE), and what the origin may send on a
	// new stream (the box's, as the box asked).
	boxInit, orInit, orStreamRecv int64
	// orConnRecvInit is the origin's whole connection window as offered: the
	// default and the box's first WINDOW_UPDATE.
	orConnRecvInit int64
	sawHeaders     bool
	orGoAway       bool
	closed         bool
	once           sync.Once
}

// relayH2 relays an HTTP/2 box connection to its HTTP/2 origin connection
// until either ends.
func (p *Proxy) relayH2(ctx context.Context, box net.Conn, up *originConn, c *Client, host string, port int) error {
	defer box.Close()
	defer up.Close()
	r := &h2relay{p: p, ctx: ctx, g: p.Guard(), c: c, host: host, port: port, streams: map[uint32]*h2stream{},
		orMax: h2MaxStreams, boxSend: h2DefaultWindow, orSend: h2DefaultWindow, boxRecv: h2ConnWindow,
		orRecv: h2DefaultWindow, boxInit: h2DefaultWindow, orInit: h2DefaultWindow,
		orStreamRecv: h2DefaultWindow, orConnRecvInit: h2DefaultWindow}
	r.cond = sync.NewCond(&r.mu)
	boxBR := bufio.NewReaderSize(box, 32<<10)
	r.box = newH2Side(box, boxBR)
	r.or = newH2Side(up.conn, up.br)
	r.box.fr.ReadMetaHeaders = hpack.NewDecoder(h2DefaultTable, nil)
	r.box.fr.MaxHeaderListSize = h2MaxHeaderList
	r.or.fr.ReadMetaHeaders = hpack.NewDecoder(h2DefaultTable, nil)

	_ = box.SetReadDeadline(time.Now().Add(helloTimeout))
	pre := make([]byte, len(http2.ClientPreface))
	if _, err := io.ReadFull(boxBR, pre); err != nil || string(pre) != http2.ClientPreface {
		return errors.New("not an HTTP/2 client preface")
	}
	f, err := r.box.fr.ReadFrame()
	if err != nil {
		return err
	}
	sf, ok := f.(*http2.SettingsFrame)
	if !ok || sf.IsAck() {
		return errors.New("an HTTP/2 client that did not open with SETTINGS")
	}
	_ = box.SetReadDeadline(time.Time{})
	var mirrored []http2.Setting
	_ = sf.ForeachSetting(func(s http2.Setting) error {
		if s.ID == http2.SettingEnablePush {
			s.Val = 0
		}
		mirrored = append(mirrored, s)
		return nil
	})
	r.boxSettings(mirrored, true)
	r.or.send(func() error {
		if _, err := r.or.bw.WriteString(http2.ClientPreface); err != nil {
			return err
		}
		return r.or.fr.WriteSettings(mirrored...)
	})
	r.box.send(func() error {
		if err := r.box.fr.WriteSettings(
			http2.Setting{ID: http2.SettingMaxConcurrentStreams, Val: h2MaxStreams},
			http2.Setting{ID: http2.SettingInitialWindowSize, Val: h2StreamWindow},
		); err != nil {
			return err
		}
		if err := r.box.fr.WriteWindowUpdate(0, h2ConnWindow-h2DefaultWindow); err != nil {
			return err
		}
		return r.box.fr.WriteSettingsAck()
	})

	go func() { defer survive("an HTTP/2 writer"); defer r.shutdown(); _ = r.box.run() }()
	go func() { defer survive("an HTTP/2 writer"); defer r.shutdown(); _ = r.or.run() }()
	orDone := make(chan struct{})
	go func() {
		defer close(orDone)
		defer survive("an HTTP/2 origin reader")
		defer r.shutdown()
		_ = r.readOrigin()
	}()
	_ = r.readBox()
	r.shutdown()
	<-orDone
	return nil
}

// shutdown ends the relay: every stream, then both writers (given a moment to
// send what they hold), then both connections.
func (r *h2relay) shutdown() {
	r.once.Do(func() {
		r.mu.Lock()
		r.closed = true
		streams := make([]*h2stream, 0, len(r.streams))
		for _, s := range r.streams {
			s.dead = true
			streams = append(streams, s)
		}
		r.cond.Broadcast()
		r.mu.Unlock()
		for _, s := range streams {
			s.up.finish(errStreamGone, nil)
			s.down.finish(errStreamGone, nil)
		}
		r.box.close()
		r.or.close()
		wait := time.After(time.Second)
		for _, d := range []chan struct{}{r.box.done, r.or.done} {
			select {
			case <-d:
			case <-wait:
			}
		}
		_ = r.box.conn.Close()
		_ = r.or.conn.Close()
	})
}

// boxSettings applies a SETTINGS frame from the box. The first one is also what
// the gateway offers the origin, so the origin side is set to receive by it.
func (r *h2relay) boxSettings(set []http2.Setting, first bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range set {
		switch s.ID {
		case http2.SettingInitialWindowSize:
			d := int64(s.Val) - r.boxInit
			r.boxInit = int64(s.Val)
			for _, st := range r.streams {
				st.boxSend += d
			}
			if first {
				r.orStreamRecv = int64(s.Val)
			}
		case http2.SettingMaxFrameSize:
			r.box.maxFrame.Store(s.Val)
			if first {
				r.or.fr.SetMaxReadFrameSize(s.Val)
			}
		case http2.SettingHeaderTableSize:
			v := s.Val
			r.box.send(func() error { r.box.enc.SetMaxDynamicTableSizeLimit(v); return nil })
			if first {
				r.or.fr.ReadMetaHeaders = hpack.NewDecoder(v, nil)
			}
		case http2.SettingMaxHeaderListSize:
			if first {
				r.or.fr.MaxHeaderListSize = s.Val
			}
		}
	}
	r.cond.Broadcast()
}

// orSettings applies a SETTINGS frame from the origin.
func (r *h2relay) orSettings(f *http2.SettingsFrame) {
	r.mu.Lock()
	_ = f.ForeachSetting(func(s http2.Setting) error {
		switch s.ID {
		case http2.SettingInitialWindowSize:
			d := int64(s.Val) - r.orInit
			r.orInit = int64(s.Val)
			for _, st := range r.streams {
				st.orSend += d
			}
		case http2.SettingMaxFrameSize:
			r.or.maxFrame.Store(s.Val)
		case http2.SettingHeaderTableSize:
			v := s.Val
			r.or.send(func() error { r.or.enc.SetMaxDynamicTableSizeLimit(v); return nil })
		case http2.SettingMaxConcurrentStreams:
			r.orMax = s.Val
			v := min(s.Val, h2MaxStreams)
			r.box.send(func() error {
				return r.box.fr.WriteSettings(http2.Setting{ID: http2.SettingMaxConcurrentStreams, Val: v})
			})
		}
		return nil
	})
	r.cond.Broadcast()
	r.mu.Unlock()
	r.or.send(func() error { return r.or.fr.WriteSettingsAck() })
}

func (r *h2relay) readBox() error {
	for {
		r.mu.Lock()
		idle := len(r.streams) == 0
		r.mu.Unlock()
		if idle {
			_ = r.box.conn.SetReadDeadline(time.Now().Add(h2IdleTimeout))
		} else {
			_ = r.box.conn.SetReadDeadline(time.Time{})
		}
		f, err := r.box.fr.ReadFrame()
		if err != nil {
			var se http2.StreamError
			if errors.As(err, &se) {
				r.box.send(func() error { return r.box.fr.WriteRSTStream(se.StreamID, se.Code) })
				if s := r.stream(se.StreamID); s != nil {
					r.reset(s, true, http2.ErrCodeCancel)
				}
				continue
			}
			var ce http2.ConnectionError
			if errors.As(err, &ce) {
				r.goAway(r.box, http2.ErrCode(ce))
			} else if isDeadline(err) {
				r.goAway(r.box, http2.ErrCodeNo)
				r.goAway(r.or, http2.ErrCodeNo)
			}
			return err
		}
		switch f := f.(type) {
		case *http2.SettingsFrame:
			if f.IsAck() {
				continue
			}
			var set []http2.Setting
			_ = f.ForeachSetting(func(s http2.Setting) error { set = append(set, s); return nil })
			r.boxSettings(set, false)
			r.box.send(func() error { return r.box.fr.WriteSettingsAck() })
		case *http2.WindowUpdateFrame:
			r.boxWindow(f)
		case *http2.MetaHeadersFrame:
			if err := r.boxHeaders(f); err != nil {
				return err
			}
		case *http2.DataFrame:
			if err := r.boxData(f); err != nil {
				return err
			}
		case *http2.RSTStreamFrame:
			if s := r.stream(f.StreamID); s != nil {
				r.reset(s, true, f.ErrCode)
			}
		case *http2.PriorityFrame:
			id, pp := f.StreamID, f.PriorityParam
			r.or.send(func() error { return r.or.fr.WritePriority(id, pp) })
		case *http2.PriorityUpdateFrame:
			id, pv := f.PrioritizedStreamID, f.Priority
			r.or.send(func() error { return r.or.fr.WritePriorityUpdate(id, pv) })
		case *http2.PingFrame:
			if !f.IsAck() {
				// The origin answers the box's ping, as it would have.
				d := f.Data
				r.or.send(func() error { return r.or.fr.WritePing(false, d) })
			}
		case *http2.GoAwayFrame:
			last, code := f.LastStreamID, f.ErrCode
			r.or.send(func() error { return r.or.fr.WriteGoAway(last, code, nil) })
		case *http2.PushPromiseFrame:
			r.goAway(r.box, http2.ErrCodeProtocol)
			return errors.New("a client sent PUSH_PROMISE")
		}
	}
}

func (r *h2relay) readOrigin() error {
	for {
		f, err := r.or.fr.ReadFrame()
		if err != nil {
			var se http2.StreamError
			if errors.As(err, &se) {
				r.or.send(func() error { return r.or.fr.WriteRSTStream(se.StreamID, se.Code) })
				if s := r.stream(se.StreamID); s != nil {
					r.reset(s, false, http2.ErrCodeInternal)
				}
				continue
			}
			var ce http2.ConnectionError
			if errors.As(err, &ce) {
				r.goAway(r.or, http2.ErrCode(ce))
			}
			return err
		}
		switch f := f.(type) {
		case *http2.SettingsFrame:
			if !f.IsAck() {
				r.orSettings(f)
			}
		case *http2.WindowUpdateFrame:
			r.orWindow(f)
		case *http2.MetaHeadersFrame:
			r.orHeaders(f)
		case *http2.DataFrame:
			if err := r.orData(f); err != nil {
				return err
			}
		case *http2.RSTStreamFrame:
			if s := r.stream(f.StreamID); s != nil {
				r.reset(s, false, f.ErrCode)
			}
		case *http2.PingFrame:
			d := f.Data
			if f.IsAck() {
				r.box.send(func() error { return r.box.fr.WritePing(true, d) })
			} else {
				r.or.send(func() error { return r.or.fr.WritePing(true, d) })
			}
		case *http2.GoAwayFrame:
			r.mu.Lock()
			r.orGoAway = true
			r.mu.Unlock()
			last, code := f.LastStreamID, f.ErrCode
			r.box.send(func() error { return r.box.fr.WriteGoAway(last, code, nil) })
		case *http2.PushPromiseFrame:
			// Push was turned off in the SETTINGS the origin was sent.
			r.goAway(r.or, http2.ErrCodeProtocol)
			return errors.New("the origin pushed with push turned off")
		}
		// ALTSVC (HTTP/3, not carried), ORIGIN (other names on this
		// connection, which the box's certificate does not cover) and
		// unknown frames go no further.
	}
}

func (r *h2relay) goAway(side *h2side, code http2.ErrCode) {
	r.mu.Lock()
	last := r.lastBoxID
	r.mu.Unlock()
	side.send(func() error { return side.fr.WriteGoAway(last, code, nil) })
}

func (r *h2relay) stream(id uint32) *h2stream {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.streams[id]
}

func (r *h2relay) boxWindow(f *http2.WindowUpdateFrame) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := int64(f.Increment)
	if f.StreamID == 0 {
		r.boxSend += n
		if !r.sawHeaders {
			// Before its first request, the box's connection window is what
			// the origin is offered too.
			r.orRecv += n
			r.orConnRecvInit += n
			r.or.send(func() error { return r.or.fr.WriteWindowUpdate(0, uint32(n)) })
		}
	} else if s := r.streams[f.StreamID]; s != nil {
		s.boxSend += n
	}
	r.cond.Broadcast()
}

func (r *h2relay) orWindow(f *http2.WindowUpdateFrame) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := int64(f.Increment)
	if f.StreamID == 0 {
		r.orSend += n
	} else if s := r.streams[f.StreamID]; s != nil {
		s.orSend += n
	}
	r.cond.Broadcast()
}

// boxHeaders opens a stream for a request, or takes its trailers.
func (r *h2relay) boxHeaders(f *http2.MetaHeadersFrame) error {
	id := f.StreamID
	fields := append([]hpack.HeaderField(nil), f.Fields...)
	r.mu.Lock()
	if s := r.streams[id]; s != nil {
		s.boxEnded = s.boxEnded || f.StreamEnded()
		r.mu.Unlock()
		if !f.StreamEnded() {
			r.reset(s, true, http2.ErrCodeProtocol)
			r.box.send(func() error { return r.box.fr.WriteRSTStream(id, http2.ErrCodeProtocol) })
			return nil
		}
		s.up.finish(io.EOF, fields)
		return nil
	}
	if id%2 == 0 || id <= r.lastBoxID {
		r.mu.Unlock()
		r.goAway(r.box, http2.ErrCodeProtocol)
		return errors.New("a client reused a stream id")
	}
	r.lastBoxID = id
	if r.orGoAway || r.closed || len(r.streams) >= h2MaxStreams {
		r.mu.Unlock()
		r.box.send(func() error { return r.box.fr.WriteRSTStream(id, http2.ErrCodeRefusedStream) })
		return nil
	}
	s := &h2stream{id: id, seq: r.seqNext, boxSend: r.boxInit, orSend: r.orInit,
		boxRecv: h2StreamWindow, orRecv: r.orStreamRecv, boxEnded: f.StreamEnded()}
	r.seqNext++
	s.up = newFlowBuf(func(n, left int) { r.consumed(s, true, n, left) })
	s.down = newFlowBuf(func(n, left int) { r.consumed(s, false, n, left) })
	r.streams[id] = s
	r.sawHeaders = true
	r.mu.Unlock()
	if f.StreamEnded() {
		s.up.finish(io.EOF, nil)
	}
	var prio *http2.PriorityParam
	if f.HasPriority() {
		pp := f.Priority
		prio = &pp
	}
	go func() {
		defer survive("an HTTP/2 request")
		r.serveStream(s, fields, prio, f.StreamEnded(), f.Truncated)
	}()
	return nil
}

func (r *h2relay) boxData(f *http2.DataFrame) error {
	n := int64(f.Length)
	r.mu.Lock()
	if n > r.boxRecv {
		r.mu.Unlock()
		r.goAway(r.box, http2.ErrCodeFlowControl)
		return errors.New("a client sent past its connection window")
	}
	r.boxRecv -= n
	s := r.streams[f.StreamID]
	if s == nil || s.boxEnded || s.dead {
		// A stream that is over: its bytes are given back at once.
		r.boxRecv += n
		r.mu.Unlock()
		if n > 0 {
			r.box.send(func() error { return r.box.fr.WriteWindowUpdate(0, uint32(n)) })
		}
		return nil
	}
	if n > s.boxRecv {
		r.boxRecv += n
		r.mu.Unlock()
		r.reset(s, true, http2.ErrCodeFlowControl)
		id := s.id
		r.box.send(func() error { return r.box.fr.WriteRSTStream(id, http2.ErrCodeFlowControl) })
		return nil
	}
	s.boxRecv -= n
	ended := f.StreamEnded()
	s.boxEnded = ended
	r.mu.Unlock()
	data := f.Data()
	if pad := int(n) - len(data); pad > 0 {
		r.consumed(s, true, pad, 1)
	}
	if len(data) > 0 {
		s.up.write(data)
	}
	if ended {
		s.up.finish(io.EOF, nil)
	}
	return nil
}

func (r *h2relay) orData(f *http2.DataFrame) error {
	n := int64(f.Length)
	r.mu.Lock()
	if n > r.orRecv {
		r.mu.Unlock()
		r.goAway(r.or, http2.ErrCodeFlowControl)
		return errors.New("the origin sent past its connection window")
	}
	r.orRecv -= n
	s := r.streams[f.StreamID]
	if s == nil || s.orEnded || s.dead {
		r.orRecv += n
		r.mu.Unlock()
		if n > 0 {
			r.or.send(func() error { return r.or.fr.WriteWindowUpdate(0, uint32(n)) })
		}
		return nil
	}
	if n > s.orRecv {
		r.orRecv += n
		r.mu.Unlock()
		r.reset(s, false, http2.ErrCodeFlowControl)
		id := s.id
		r.or.send(func() error { return r.or.fr.WriteRSTStream(id, http2.ErrCodeFlowControl) })
		return nil
	}
	s.orRecv -= n
	ended := f.StreamEnded()
	s.orEnded = ended
	r.mu.Unlock()
	data := f.Data()
	if pad := int(n) - len(data); pad > 0 {
		r.consumed(s, false, pad, 1)
	}
	if len(data) > 0 {
		s.down.write(data)
	}
	if ended {
		s.down.finish(io.EOF, nil)
	}
	return nil
}

// consumed gives back n bytes the box (fromBox) or the origin sent on s, once
// enough has been read or nothing is left held.
func (r *h2relay) consumed(s *h2stream, fromBox bool, n, left int) {
	r.mu.Lock()
	var si, ci int64
	if fromBox {
		s.pendBox += int64(n)
		r.pendBox += int64(n)
		if s.pendBox >= min(h2UpdateAt, h2StreamWindow/2) || left == 0 {
			if !s.boxEnded && !s.dead {
				si = s.pendBox
				s.boxRecv += si
			}
			s.pendBox = 0
		}
		if r.pendBox >= min(h2UpdateAt, h2ConnWindow/2) || left == 0 {
			ci = r.pendBox
			r.boxRecv += ci
			r.pendBox = 0
		}
	} else {
		s.pendOr += int64(n)
		r.pendOr += int64(n)
		if s.pendOr >= min(h2UpdateAt, max(r.orStreamRecv/2, 1)) || left == 0 {
			if !s.orEnded && !s.dead {
				si = s.pendOr
				s.orRecv += si
			}
			s.pendOr = 0
		}
		if r.pendOr >= min(h2UpdateAt, max(r.orConnRecvInit/2, 1)) || left == 0 {
			ci = r.pendOr
			r.orRecv += ci
			r.pendOr = 0
		}
	}
	r.mu.Unlock()
	if si == 0 && ci == 0 {
		return
	}
	side := r.or
	if fromBox {
		side = r.box
	}
	id := s.id
	side.send(func() error {
		if si > 0 {
			if err := side.fr.WriteWindowUpdate(id, uint32(si)); err != nil {
				return err
			}
		}
		if ci > 0 {
			return side.fr.WriteWindowUpdate(0, uint32(ci))
		}
		return nil
	})
}

// sendData sends data on s within the peer's windows, the last frame carrying
// END_STREAM when end is set.
func (r *h2relay) sendData(s *h2stream, toBox bool, data []byte, end bool) error {
	side := r.or
	if toBox {
		side = r.box
	}
	first := true
	for first || len(data) > 0 {
		first = false
		k := 0
		r.mu.Lock()
		for {
			if s.dead || r.closed {
				r.mu.Unlock()
				return errStreamGone
			}
			conn, str := &r.orSend, &s.orSend
			if toBox {
				conn, str = &r.boxSend, &s.boxSend
			}
			if len(data) == 0 {
				break
			}
			if *conn > 0 && *str > 0 {
				k = int(min(int64(len(data)), *conn, *str, int64(side.maxFrame.Load())))
				*conn -= int64(k)
				*str -= int64(k)
				break
			}
			r.cond.Wait()
		}
		r.mu.Unlock()
		part := data[:k]
		data = data[k:]
		last := end && len(data) == 0
		id := s.id
		side.send(func() error { return side.fr.WriteData(id, last, part) })
	}
	return nil
}

// pump passes src on as s's body, then its trailers or the end of the stream.
func (r *h2relay) pump(s *h2stream, toBox bool, src io.Reader, trailers func() []hpack.HeaderField) (int64, error) {
	side := r.or
	if toBox {
		side = r.box
	}
	var sent int64
	for {
		buf := make([]byte, side.maxFrame.Load())
		n, err := src.Read(buf)
		if err != nil && err != io.EOF {
			return sent, err
		}
		end := err == io.EOF
		var tr []hpack.HeaderField
		if end {
			tr = trailers()
		}
		if n > 0 || (end && len(tr) == 0) {
			if e := r.sendData(s, toBox, buf[:n], end && len(tr) == 0); e != nil {
				return sent, e
			}
			sent += int64(n)
		}
		if end {
			if len(tr) > 0 {
				id := s.id
				side.send(func() error { return side.writeHeaders(id, tr, true, nil) })
			}
			return sent, nil
		}
	}
}

// takeTurn waits until s may send its HEADERS to the origin: every stream the
// box opened before it has sent or given up its own, and (slot) the origin
// has room for another stream.
func (r *h2relay) takeTurn(s *h2stream, slot bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for r.seqTurn != s.seq || (slot && !s.dead && r.open >= int(r.orMax)) {
		if r.closed {
			return false
		}
		r.cond.Wait()
	}
	return true
}

func (r *h2relay) passTurn() {
	r.mu.Lock()
	r.seqTurn++
	r.cond.Broadcast()
	r.mu.Unlock()
}

// skipTurn gives up s's turn without sending anything to the origin.
func (r *h2relay) skipTurn(s *h2stream) {
	if r.takeTurn(s, false) {
		r.passTurn()
	}
}

// reset ends s after a reset from the box (fromBox) or the origin, telling the
// other side when it knows of the stream.
func (r *h2relay) reset(s *h2stream, fromBox bool, code http2.ErrCode) {
	r.mu.Lock()
	if s.dead {
		r.mu.Unlock()
		return
	}
	s.dead = true
	opened, answeredOrEnded := s.opened, s.finished
	r.cond.Broadcast()
	r.mu.Unlock()
	s.up.drop()
	s.down.drop()
	id := s.id
	if fromBox && opened {
		r.or.send(func() error { return r.or.fr.WriteRSTStream(id, code) })
	}
	if !fromBox && !answeredOrEnded {
		r.box.send(func() error { return r.box.fr.WriteRSTStream(id, code) })
	}
	r.done(s, true, 0)
	r.done(s, false, 0)
}

// done marks one direction of s over; with both, s is forgotten and its
// traffic counted.
func (r *h2relay) done(s *h2stream, upSide bool, n int64) {
	r.mu.Lock()
	if upSide && !s.upDone {
		s.upDone, s.upN = true, n
	}
	if !upSide && !s.downDone {
		s.downDone, s.downN = true, n
	}
	report := false
	if s.upDone && s.downDone && !s.finished {
		s.finished = true
		delete(r.streams, s.id)
		if s.opened {
			r.open--
		}
		r.cond.Broadcast()
		report = s.verdict != "block"
	}
	r.mu.Unlock()
	if report {
		r.p.traffic(r.c, r.host, s.upN, s.downN, s.verdict)
	}
}

// answer answers s from the gateway itself (a block, a failure) and ends it.
func (r *h2relay) answer(s *h2stream, status int, reason, msg string) {
	r.mu.Lock()
	if s.dead || s.answered {
		r.mu.Unlock()
		return
	}
	s.answered = true
	boxEnded := s.boxEnded
	r.mu.Unlock()
	body := []byte(msg + "\n")
	id := s.id
	fields := []hpack.HeaderField{
		{Name: ":status", Value: strconv.Itoa(status)},
		{Name: "content-type", Value: "text/plain; charset=utf-8"},
		{Name: "x-silo-filter", Value: reason},
		{Name: "content-length", Value: strconv.Itoa(len(body))},
	}
	r.box.send(func() error { return r.box.writeHeaders(id, fields, false, nil) })
	_ = r.sendData(s, true, body, true)
	if !boxEnded {
		// The box may still be sending a body nobody will read.
		r.box.send(func() error { return r.box.fr.WriteRSTStream(id, http2.ErrCodeNo) })
	}
	s.up.drop()
	r.mu.Lock()
	opened := s.opened
	r.mu.Unlock()
	if opened {
		r.or.send(func() error { return r.or.fr.WriteRSTStream(id, http2.ErrCodeCancel) })
		s.down.drop()
	}
	r.done(s, true, 0)
	r.done(s, false, int64(len(body)))
}

// payloadOf2 is the text the shape checks read for an HTTP/2 request.
func payloadOf2(method, path string, fields []hpack.HeaderField, body []byte) string {
	var b strings.Builder
	b.WriteString(method)
	b.WriteByte(' ')
	b.WriteString(path)
	b.WriteByte('\n')
	for _, f := range fields {
		if f.IsPseudo() {
			continue
		}
		b.WriteString(f.Name)
		b.WriteString(": ")
		b.WriteString(f.Value)
		b.WriteByte('\n')
	}
	if len(body) > 0 {
		b.WriteByte('\n')
		b.Write(body)
	}
	return b.String()
}

// serveStream judges one request and sends it on.
func (r *h2relay) serveStream(s *h2stream, fields []hpack.HeaderField, prio *http2.PriorityParam, endOnHeaders, truncated bool) {
	var method, path, authority, hostHdr, length string
	for _, f := range fields {
		switch f.Name {
		case ":method":
			method = f.Value
		case ":path":
			path = f.Value
		case ":authority":
			authority = f.Value
		case "host":
			hostHdr = f.Value
		case "content-length":
			length = f.Value
		}
	}
	r.mu.Lock()
	s.method = method
	r.mu.Unlock()
	if truncated {
		r.skipTurn(s)
		r.answer(s, http.StatusRequestHeaderFieldsTooLarge, "bad_request", "Silo network filter: the request's headers are too large.")
		return
	}
	if authority == "" {
		authority = hostHdr
	}
	if authority != "" {
		// One connection is for one origin: the box was handed a certificate
		// for this name alone, and the verdict judged it.
		if ah, ap := hostPort(authority, r.port); ah != r.host || ap != r.port {
			r.skipTurn(s)
			r.answer(s, http.StatusMisdirectedRequest, "misdirected", "Silo network filter: this connection is for "+r.host+"; "+ah+" needs a connection of its own.")
			return
		}
	}
	var head []byte
	ended := endOnHeaders
	if !endOnHeaders {
		head, ended = s.up.head(payloadCap, h2HeadWait)
	}
	size := int64(len(head))
	if n, err := strconv.ParseInt(length, 10, 64); err == nil && n >= 0 {
		size = n
	}
	g, c, host := r.g, r.c, r.host
	v := g.Check(r.ctx, Request{Client: c, Host: host, Port: r.port, Proto: "https", Method: method,
		Path: path, Payload: payloadOf2(method, path, fields, head), Size: size, Secure: true})
	if v.Block {
		r.p.reportVerdict(c, host, v, 0, 0)
		r.p.traffic(c, host, 0, 0, "block")
		r.mu.Lock()
		s.verdict = "block"
		r.mu.Unlock()
		r.skipTurn(s)
		r.answer(s, http.StatusForbidden, v.Reason, blockText(v.Detail))
		return
	}
	if v.Flag {
		r.p.reportVerdict(c, host, v, size, 0)
	}
	b := g.State.bot(c)
	swapHost := b.surrogateHost(host)
	out := make([]hpack.HeaderField, 0, len(fields))
	for _, f := range fields {
		if swapHost && f.Name == "accept-encoding" {
			// The answer is read for the real value, which a compressed
			// body would hide; ask for it plain.
			continue
		}
		if swapHost && !f.IsPseudo() {
			f.Value = b.swapHeader(f.Value, host)
		}
		out = append(out, f)
	}
	if !r.takeTurn(s, true) {
		return
	}
	r.mu.Lock()
	dead := s.dead
	if !dead {
		s.opened = true
		s.swapHost = swapHost
		s.verdict = verdictName(v)
		r.open++
	}
	r.mu.Unlock()
	if dead {
		r.passTurn()
		r.done(s, true, 0)
		r.done(s, false, 0)
		return
	}
	id := s.id
	endNow := endOnHeaders
	r.or.send(func() error { return r.or.writeHeaders(id, out, endNow, prio) })
	r.passTurn()
	if endNow {
		r.done(s, true, 0)
		return
	}
	var rest io.Reader = bytes.NewReader(head)
	if !ended {
		rest = io.MultiReader(rest, s.up)
	}
	src := newReplacer(rest, b.bodySwaps(host, true))
	leakIn := ""
	sent, err := r.pump(s, false, src, func() []hpack.HeaderField {
		var tr []hpack.HeaderField
		for _, f := range s.up.trailerFields() {
			if name, _ := b.leak(f.Value, host, true); name != "" {
				leakIn = name
				continue
			}
			f.Value = b.swapHeader(f.Value, host)
			tr = append(tr, f)
		}
		return tr
	})
	if name := leakedFrom(src); name != "" || leakIn != "" {
		if name == "" {
			name = leakIn
		}
		lv := Verdict{Block: true, Reason: "surrogate_leak", Detail: "secret " + name + " tried to leave to " + host}
		r.p.reportVerdict(c, host, lv, sent, 0)
		r.p.traffic(c, host, sent, 0, "block")
		r.mu.Lock()
		s.verdict = "block"
		r.mu.Unlock()
		r.or.send(func() error { return r.or.fr.WriteRSTStream(id, http2.ErrCodeCancel) })
		r.mu.Lock()
		answered := s.answered
		r.mu.Unlock()
		if answered {
			r.reset(s, false, http2.ErrCodeCancel)
		} else {
			r.answer(s, http.StatusForbidden, lv.Reason, blockText(lv.Detail))
		}
		return
	}
	if err == nil && length == "" {
		if fv := g.Uploaded(c, host, sent-int64(len(head))); fv.Flag {
			r.p.reportVerdict(c, host, fv, sent, 0)
		}
	}
	r.done(s, true, sent)
}

// orHeaders takes the origin's answer headers for a stream: an interim one
// passed on, the final one served by serveResponse, or trailers.
func (r *h2relay) orHeaders(f *http2.MetaHeadersFrame) {
	fields := append([]hpack.HeaderField(nil), f.Fields...)
	r.mu.Lock()
	s := r.streams[f.StreamID]
	if s == nil || s.dead {
		r.mu.Unlock()
		return
	}
	if s.respSeen {
		s.orEnded = s.orEnded || f.StreamEnded()
		r.mu.Unlock()
		s.down.finish(io.EOF, fields)
		return
	}
	status := f.PseudoValue("status")
	if len(status) == 3 && status[0] == '1' && status != "101" {
		swap := s.swapHost
		r.mu.Unlock()
		out := r.answerFields(fields, swap)
		id := s.id
		r.box.send(func() error { return r.box.writeHeaders(id, out, false, nil) })
		return
	}
	s.respSeen = true
	if s.answered {
		// The gateway already answered (a leak): the origin's is dropped.
		r.mu.Unlock()
		return
	}
	s.answered = true
	ended := f.StreamEnded()
	s.orEnded = s.orEnded || ended
	r.mu.Unlock()
	if ended {
		s.down.finish(io.EOF, nil)
	}
	go func() {
		defer survive("an HTTP/2 answer")
		r.serveResponse(s, fields, ended)
	}()
}

// answerFields is an answer's headers as the box gets them: no Alt-Svc (HTTP/3
// is not carried), and the real value of a surrogate written back over.
func (r *h2relay) answerFields(fields []hpack.HeaderField, swap bool) []hpack.HeaderField {
	b := r.g.State.bot(r.c)
	out := make([]hpack.HeaderField, 0, len(fields))
	for _, f := range fields {
		if f.Name == "alt-svc" {
			continue
		}
		if swap {
			f.Value = b.swapBack(f.Value)
		}
		out = append(out, f)
	}
	return out
}

// serveResponse passes the origin's answer to the box.
func (r *h2relay) serveResponse(s *h2stream, fields []hpack.HeaderField, endOnHeaders bool) {
	r.mu.Lock()
	swap, method := s.swapHost, s.method
	r.mu.Unlock()
	out := r.answerFields(fields, swap)
	id := s.id
	if endOnHeaders {
		r.box.send(func() error { return r.box.writeHeaders(id, out, true, nil) })
		r.done(s, false, 0)
		return
	}
	b := r.g.State.bot(r.c)
	var body io.Reader = s.down
	if swap {
		enc := ""
		for _, f := range out {
			if f.Name == "content-encoding" {
				enc = strings.TrimSpace(f.Value)
			}
		}
		if enc != "" && !strings.EqualFold(enc, "identity") && method != http.MethodHead {
			dec, err := decoder(enc, body)
			if err != nil {
				r.or.send(func() error { return r.or.fr.WriteRSTStream(id, http2.ErrCodeCancel) })
				r.mu.Lock()
				s.answered = false
				r.mu.Unlock()
				r.answer(s, http.StatusBadGateway, "bad_answer", "Silo network filter: "+r.host+" answered in an encoding the filter cannot read ("+enc+"), so the answer cannot be passed on.")
				return
			}
			body = dec
			kept := out[:0]
			for _, f := range out {
				if f.Name != "content-encoding" && f.Name != "content-length" {
					kept = append(kept, f)
				}
			}
			out = kept
		}
		body = newReplacer(body, b.backSwaps())
	}
	head, pre, err := peekHead(body)
	if err != nil && err != io.EOF {
		if errors.Is(err, errStreamGone) {
			r.done(s, false, 0)
			return
		}
		f := upstreamFailure(stageBody, r.host, r.port, err)
		r.or.send(func() error { return r.or.fr.WriteRSTStream(id, http2.ErrCodeCancel) })
		r.mu.Lock()
		s.answered = false
		r.mu.Unlock()
		r.answer(s, f.status, f.reason, f.Text())
		return
	}
	ctype := ""
	for _, f := range out {
		if f.Name == "content-type" {
			ctype = f.Value
		}
	}
	if v := r.g.CheckResponse(r.c, r.host, head, ctype); v.Flag {
		r.p.reportVerdict(r.c, r.host, v, 0, 0)
	}
	r.box.send(func() error { return r.box.writeHeaders(id, out, false, nil) })
	sent, err := r.pump(s, true, pre, func() []hpack.HeaderField {
		return r.answerFields(s.down.trailerFields(), swap)
	})
	if err != nil && !errors.Is(err, errStreamGone) {
		r.or.send(func() error { return r.or.fr.WriteRSTStream(id, http2.ErrCodeCancel) })
		r.reset(s, false, http2.ErrCodeInternal)
		return
	}
	r.done(s, false, sent)
}

// blockText is the words of a block the gateway answers with.
func blockText(detail string) string {
	msg := "Blocked by the Silo network filter."
	if detail != "" {
		msg += " " + detail
	}
	return msg
}
