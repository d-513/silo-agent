package egress

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

const (
	h2DefaultWindow = 65535
	h2MaxWindow     = 1<<31 - 1
	h2DefaultTable  = 4096
	// h2Frame is the largest frame sent to either end: what every peer takes,
	// and what browsers send whatever more they are offered.
	h2Frame = 16384
	// h2MaxRead is the largest frame read. An end that was told of less keeps
	// to it; this only bounds one that does not.
	h2MaxRead = 1 << 20
	// h2MaxHeaderList bounds one message's headers as decoded, and
	// h2MaxHeaderWire as sent.
	h2MaxHeaderList = 1 << 20
	h2MaxHeaderWire = 1 << 20
	// h2WriteCost is what a queued write is taken to hold beside its bytes.
	h2WriteCost = 128
	// h2Controls is how many frames that carry nothing (acknowledgements,
	// resets, window updates) may wait for one end. Past half of it the other
	// end is no longer read from; past all of it the end itself is asking for
	// them faster than it takes them, which is a flood (Go's server draws the
	// line at the same number).
	h2Controls = 10000
)

// h2side is one end the relay speaks to: its framer, its header tables, and one
// writer that sends what was queued in order, so a reader never waits on a
// write to the end it reads.
type h2side struct {
	conn   net.Conn
	fr     *http2.Framer
	bw     *bufio.Writer
	enc    *hpack.Encoder // the writer's alone
	encBuf bytes.Buffer
	dec    *hpack.Decoder // the reader's alone
	// table, when set, is the header table size that end was newly told.
	table atomic.Uint32

	// Under the relay's lock: what may still be sent to this end in all, what
	// on a new stream, and the streams with more to send than that.
	win, init int64
	waiting   []*h2stream

	mu    sync.Mutex
	cond  *sync.Cond
	queue []h2write
	// held is what is queued or being written, in bytes, at most limit before
	// the other end is kept waiting, and controls how many of those writes
	// carry nothing. The other end's windows bound neither: they are the box's
	// to name, and one that asks for a large answer and stops reading would
	// have the gateway hold all of it.
	held, limit int
	controls    int
	closed      bool
	// broke is why nothing more can be written, when that is not close's
	// doing.
	broke error
	grace time.Duration
	done  chan struct{}
}

// h2write is one queued write and how much it holds, 0 for one that carries
// nothing.
type h2write struct {
	f func() error
	n int
}

// errFlood is an end that has the gateway answer it faster than it reads the
// answers.
var errFlood = errors.New("it asks for more than it reads")

// newH2Side is the end behind conn, with at most limit bytes waiting for it
// before the other end is kept waiting.
func newH2Side(conn net.Conn, r io.Reader, limit int) *h2side {
	s := &h2side{conn: conn, bw: bufio.NewWriterSize(conn, 32<<10), done: make(chan struct{}), win: h2DefaultWindow, init: h2DefaultWindow,
		limit: limit}
	s.fr = http2.NewFramer(s.bw, r)
	s.fr.SetReuseFrames()
	s.fr.SetMaxReadFrameSize(h2MaxRead)
	s.enc = hpack.NewEncoder(&s.encBuf)
	s.dec = hpack.NewDecoder(h2DefaultTable, nil)
	s.cond = sync.NewCond(&s.mu)
	return s
}

// send queues a write that carries nothing. Writes run in the order they were
// queued, on the side's writer only.
func (s *h2side) send(f func() error) { s.sendN(0, f) }

// sendN queues a write that holds n bytes.
func (s *h2side) sendN(n int, f func() error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.queue = append(s.queue, h2write{f, n})
	s.held += n + h2WriteCost
	if n == 0 {
		if s.controls++; s.controls > h2Controls {
			s.closed, s.broke, s.queue = true, errFlood, nil
			_ = s.conn.SetWriteDeadline(time.Unix(1, 0))
		}
	}
	s.cond.Broadcast()
}

// room waits until what is queued is little enough to be worth adding to.
func (s *h2side) room() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.full() && !s.closed {
		s.cond.Wait()
	}
}

func (s *h2side) full() bool { return s.held > s.limit || s.controls > h2Controls/2 }

// wrote takes one write off what is held.
func (s *h2side) wrote(w h2write) {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.full()
	s.held -= w.n + h2WriteCost
	if w.n == 0 {
		s.controls--
	}
	if was && !s.full() {
		s.cond.Broadcast()
	}
}

// close takes no more writes. What is queued is still written, as long as it
// goes within grace.
func (s *h2side) close(grace time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed, s.grace = true, grace
	_ = s.conn.SetWriteDeadline(time.Now().Add(grace))
	s.cond.Broadcast()
}

// run writes what is queued until close, or until the end stops taking it.
func (s *h2side) run() error {
	defer close(s.done)
	for {
		s.mu.Lock()
		for len(s.queue) == 0 && !s.closed {
			s.cond.Wait()
		}
		q := s.queue
		s.queue = nil
		closed, broke, grace := s.closed, s.broke, s.grace
		s.mu.Unlock()
		if broke != nil {
			return broke
		}
		if closed && len(q) == 0 {
			return nil
		}
		if closed {
			_ = s.conn.SetWriteDeadline(time.Now().Add(grace))
		}
		var err error
		for i, w := range q {
			if err = w.f(); err != nil {
				break
			}
			// What went out is let go of at once, not with the batch.
			q[i] = h2write{}
			s.wrote(w)
		}
		if err == nil {
			err = s.bw.Flush()
		}
		if err != nil {
			s.mu.Lock()
			if s.broke != nil {
				err = s.broke
			}
			s.closed, s.queue = true, nil
			s.cond.Broadcast()
			s.mu.Unlock()
			return err
		}
	}
}

// headers queues fields as HEADERS and as many CONTINUATION frames as they
// need.
func (s *h2side) headers(id uint32, fields []hpack.HeaderField, end bool, prio *http2.PriorityParam) {
	s.sendN(fieldBytes(fields), func() error {
		s.encBuf.Reset()
		for _, f := range fields {
			if err := s.enc.WriteField(f); err != nil {
				return err
			}
		}
		block := s.encBuf.Bytes()
		first := h2Frame
		if prio != nil {
			first -= 5
		}
		frag := block[:min(len(block), first)]
		block = block[len(frag):]
		p := http2.HeadersFrameParam{StreamID: id, BlockFragment: frag, EndStream: end, EndHeaders: len(block) == 0}
		if prio != nil {
			p.Priority = *prio
		}
		if err := s.fr.WriteHeaders(p); err != nil {
			return err
		}
		for len(block) > 0 {
			n := min(len(block), h2Frame)
			if err := s.fr.WriteContinuation(id, n == len(block), block[:n]); err != nil {
				return err
			}
			block = block[n:]
		}
		return nil
	})
}

func (s *h2side) data(id uint32, p []byte, end bool) {
	s.sendN(len(p)+1, func() error { return s.fr.WriteData(id, end, p) })
}

func (s *h2side) reset(id uint32, code http2.ErrCode) {
	s.send(func() error { return s.fr.WriteRSTStream(id, code) })
}

func (s *h2side) windowUpdate(id uint32, n int64) {
	s.send(func() error { return s.fr.WriteWindowUpdate(id, uint32(n)) })
}

func (s *h2side) settings(set ...http2.Setting) {
	s.sendN(8*len(set), func() error { return s.fr.WriteSettings(set...) })
}

func (s *h2side) ping(ack bool, data [8]byte) {
	s.send(func() error { return s.fr.WritePing(ack, data) })
}

func (s *h2side) goAway(last uint32, code http2.ErrCode, debug []byte) {
	debug = bytes.Clone(debug)
	s.sendN(len(debug)+1, func() error { return s.fr.WriteGoAway(last, code, debug) })
}

// fieldBytes is what a header list holds.
func fieldBytes(fields []hpack.HeaderField) int {
	n := 1
	for _, f := range fields {
		n += int(f.Size())
	}
	return n
}

// headerBlock is what a header block's frames have in common.
type headerBlock interface {
	HeaderBlockFragment() []byte
	HeadersEnded() bool
}

// readFields reads the rest of the header block f begins and decodes it. The
// fields are taken as they are: whether a name or a value is one a client takes
// is the client's to say, and the two ends of this relay are. tooBig says there
// were more than the gateway holds.
func (s *h2side) readFields(f headerBlock) (fields []hpack.HeaderField, tooBig bool, err error) {
	size, wire := 0, 0
	if v := s.table.Swap(0); v != 0 {
		s.dec.SetAllowedMaxDynamicTableSize(v)
		s.dec.SetMaxDynamicTableSize(v)
	}
	s.dec.SetEmitFunc(func(hf hpack.HeaderField) {
		if size += int(hf.Size()); size > h2MaxHeaderList {
			tooBig = true
			return
		}
		fields = append(fields, hf)
	})
	for {
		frag := f.HeaderBlockFragment()
		if wire += len(frag); wire > h2MaxHeaderWire {
			return nil, true, http2.ConnectionError(http2.ErrCodeEnhanceYourCalm)
		}
		if _, err := s.dec.Write(frag); err != nil {
			return nil, false, http2.ConnectionError(http2.ErrCodeCompression)
		}
		if f.HeadersEnded() {
			break
		}
		next, err := s.fr.ReadFrame()
		if err != nil {
			return nil, false, err
		}
		cf, ok := next.(*http2.ContinuationFrame)
		if !ok {
			return nil, false, http2.ConnectionError(http2.ErrCodeProtocol)
		}
		f = cf
	}
	if err := s.dec.Close(); err != nil {
		return nil, false, http2.ConnectionError(http2.ErrCodeCompression)
	}
	return fields, tooBig, nil
}

// h2flow is one direction of a stream: what came from one end and waits to go
// to the other. Everything in it is under the relay's lock.
type h2flow struct {
	to *h2side
	// win is what that end still takes on this stream.
	win int64
	q   [][]byte
	n   int
	// ended says the source is done: after q go the trailers, or the end of
	// the stream.
	ended    bool
	trailers []hpack.HeaderField
	// fieldsN is what the headers and trailers not yet sent hold.
	fieldsN int64
	// rst, when set, resets the stream once q has gone (after the end, when
	// it ended). quiet lets go of it then without a word: the connection's
	// own end is what will tell.
	rst   *http2.ErrCode
	quiet bool
	// own marks bytes the gateway made, or made of others: the source's
	// windows are not kept by them.
	own bool
	// What was sent.
	head, fin, dead bool
	total           int64
	waiting         bool
}

// closed reports that nothing more is sent this way.
func (f *h2flow) closed() bool { return f.dead || f.fin }

func (f *h2flow) push(p []byte) {
	f.q = addPart(f.q, p)
	f.n += len(p)
}

// addPart adds p to parts, to the last of them while that is less than a
// frame: an end that sends a byte at a time must not cost a slice for each.
func addPart(parts [][]byte, p []byte) [][]byte {
	if len(p) == 0 {
		return parts
	}
	if k := len(parts) - 1; k >= 0 && len(parts[k])+len(p) <= h2Frame {
		parts[k] = append(parts[k], p...)
		return parts
	}
	return append(parts, p)
}

// drop empties the queue and says how much was in it.
func (f *h2flow) drop() int {
	n := f.n
	f.q, f.n = nil, 0
	return n
}

// pullBuf holds an answer's body between the reader that got it and the decoder
// that reads it. It never blocks a write: flow control bounds what an origin
// may send ahead.
type pullBuf struct {
	// took is told of every byte read, as it is read: a decoder may read a
	// good deal before it has anything to show for it (a whole block), and an
	// origin whose window came back only with the output would be left with
	// none, and the decoder with nothing to read.
	took func(n int)

	mu     sync.Mutex
	cond   *sync.Cond
	chunks [][]byte
	n      int
	err    error
}

func newPullBuf(took func(n int)) *pullBuf {
	b := &pullBuf{took: took}
	b.cond = sync.NewCond(&b.mu)
	return b
}

// write adds p, and err (io.EOF: the body's end) when it is the last. It
// reports whether p was taken: after the end nothing is.
func (b *pullBuf) write(p []byte, err error) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return false
	}
	b.chunks = addPart(b.chunks, p)
	b.n += len(p)
	b.err = err
	b.cond.Signal()
	return true
}

// drop ends the body at once and says how much of it was never read.
func (b *pullBuf) drop() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := b.n
	b.chunks, b.n, b.err = nil, 0, errStreamGone
	b.cond.Signal()
	return n
}

func (b *pullBuf) Read(p []byte) (int, error) {
	k, err := b.read(p)
	if k > 0 && b.took != nil {
		b.took(k)
	}
	return k, err
}

func (b *pullBuf) read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for b.n == 0 && b.err == nil {
		b.cond.Wait()
	}
	if b.n == 0 {
		return 0, b.err
	}
	k := copy(p, b.chunks[0])
	if b.chunks[0] = b.chunks[0][k:]; len(b.chunks[0]) == 0 {
		b.chunks = b.chunks[1:]
	}
	b.n -= k
	return k, nil
}

var errStreamGone = errors.New("the stream was reset")
