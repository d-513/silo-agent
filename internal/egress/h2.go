package egress

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

// The HTTP/2 relay. A box that speaks HTTP/2 to an origin that does gets one
// origin connection of its own, and every frame that shapes how a client
// looks is the box's: its SETTINGS in its order (push turned off, since pushes
// are not relayed), its WINDOW_UPDATEs, its PRIORITY frames, its stream ids,
// and each request's header fields, pseudo-headers first, in its order and
// case. What the gateway changes is only what it must: a surrogate swapped,
// Accept-Encoding dropped where an answer is read for a real value, and the
// HPACK encoding (its own table on each side).
//
// What holds it together:
//
//   - One lock over every stream's state, and a frame is queued to an end
//     under it, so the order frames go out in is the order things happened in:
//     never a reset before the headers that open a stream, or after its end,
//     either of which costs a client the whole connection.
//   - Nothing waits. A request is judged where it is read (its origin is
//     known, so there is nothing to look up), its headers go out at once, and
//     each part of a body goes on as it comes, or stands in its stream's queue
//     until the other end has room. The one exception is a body from a Bot
//     that has stand-ins, whose start is waited for a moment.
//   - The box's windows are the origin's: what the box says it can take is
//     what the origin is told, no more and no later, so an answer comes as
//     fast as it would have without the gateway. Windows towards the box are
//     the gateway's own.
//   - An origin connection that ends is no error of the streams that are
//     complete: they are delivered first, and what the origin never took up is
//     handed back to the box as such, which it sends again by itself.
const (
	// h2Held is what the connections of one box may have the gateway hold
	// together, roughly: each is given its part of it as it begins (see
	// h2Share), at most h2ShareMax and at least h2ShareMin. A browser's few
	// dozen never notice; a box that opens every connection it may and reads
	// none does not take the memory every Bot's network runs in.
	h2Held     = 64 << 20
	h2ShareMax = 4 << 20
	h2ShareMin = 64 << 10
	// h2StreamWindow is how far ahead the box may send one request's body,
	// and h2QueueMax how much may wait to be written to one end.
	h2StreamWindow = 256 << 10
	h2QueueMax     = 1 << 20
	// h2TableMax is the largest header table an end may have the other use: a
	// browser asks for 64 KB.
	h2TableMax = 1 << 20
	// h2ShortField is how long a path or a priority may be to be kept with its
	// stream.
	h2ShortField = 8 << 10
	// h2MaxStreams is how many streams the box is told it may open at once
	// until the origin says, h2StreamsCap the most it is told, and one past
	// it by h2StreamsOver (it had not heard yet) is refused.
	h2MaxStreams  = 100
	h2StreamsCap  = 1000
	h2StreamsOver = 256
	// h2IdleTimeout ends a connection with no stream open for this long,
	// longer than origins keep one, so the origin usually ends it first; one
	// the origin said it is leaving is not kept that long.
	h2IdleTimeout    = 5 * time.Minute
	h2LeavingTimeout = 10 * time.Second
)

// h2stream is one request and its answer. Everything in it is under the
// relay's lock.
type h2stream struct {
	id uint32
	// toOr carries the request, toBox the answer.
	toOr, toBox h2flow
	// boxRecv and orRecv are what each end may still send the gateway;
	// boxPend and orPend what it sent that was dealt with and not yet given
	// back.
	boxRecv, orRecv int64
	boxPend, orPend int64
	// owed is what of the box's bytes the connection's window is still short
	// of, and unread what the stream's is: never more than is held here.
	// Of owed, waitN was given back early, because the stream's turn had not
	// come (see wait).
	owed, unread, waitN int64

	// The request, until its HEADERS go out.
	fields       []hpack.HeaderField
	prio         *http2.PriorityParam
	endOnHeaders bool
	prioUpdate   string
	credit       int64 // the box's WINDOW_UPDATEs that came before
	method, path string

	// raw is the body held back for the verdict, which judged says was made;
	// ready says the request may go out, and opened that it did.
	raw                   [][]byte
	rawN                  int
	judged, ready, opened bool
	verdict               string
	g                     *Guard
	// seen is the start of the body, for the shape checks, past the judge0
	// bytes the verdict saw; size is how much of the body the verdict counted.
	seen          []byte
	shaped, added bool
	judge0        int
	size          int64

	swapHost bool
	up, down *replacer
	sniff    *sniffer
	// pull is set when the answer must be decoded to be read, and pulling
	// while that goes on.
	pull    *pullBuf
	pulling bool

	boxEnded, orEnded bool // that end finished its half
	boxReset, orReset bool // or broke the stream off
	answered          bool // the origin's final headers came
	replied           bool // the gateway answered itself
	counted           bool // no longer one of the origin's open streams
	gone              bool
}

type h2relay struct {
	p    *Proxy
	ctx  context.Context
	c    *Client
	up   *originConn
	host string
	port int
	box  *h2side
	or   *h2side

	// share is how much of one thing this connection may have the gateway
	// hold (see h2Held), stream what one request may of its body.
	share, stream int64

	over chan struct{}
	once sync.Once

	mu sync.Mutex
	// cond is told when decoded bytes go on, or bytes to decode are read.
	cond *sync.Cond
	// What is held beside what the windows bound: the headers and trailers
	// not yet sent, the bodies of requests whose turn has not come, the starts
	// of bodies kept for their checks and those being checked, answers decoded
	// and answers still to be.
	fieldsN, waitN, seenN, checkN, decodedN, pullN int64

	streams map[uint32]*h2stream
	// pending are the requests that have not gone to the origin, in the order
	// the box made them: they go in that order, or the origin would take an
	// earlier id as closed.
	pending   []*h2stream
	lastBoxID uint32
	open      int    // streams the origin has and has not finished
	orMax     uint32 // how many it takes at once
	// What each end may still send on the connection, and what it sent that
	// was dealt with and not yet given back.
	boxRecv, orRecv int64
	boxPend, orPend int64
	// orInit is the origin's connection window as it was offered before the
	// first request.
	orInit int64
	// excess is how much the box was sent that the origin was not: the box
	// gives it back with the rest, and it is not the origin's.
	excess int64
	// again are the requests the box was once asked to make a second time
	// because the origin broke them off unanswered (see orRST).
	again map[string]bool
	// told is the last stream id the box was told the origin took up.
	told    uint32
	leaving bool // the origin said it takes no new streams
	orGone  bool // the origin's connection ended
	closed  bool
	idle    *time.Timer
}

// h2Share is how much a new connection of a box with open others may have the
// gateway hold.
func h2Share(open int) int64 {
	return min(max(h2Held/int64(max(open, 1)), h2ShareMin), h2ShareMax)
}

// relayH2 relays an HTTP/2 box connection to its HTTP/2 origin connection
// until either ends.
func (p *Proxy) relayH2(ctx context.Context, box net.Conn, up *originConn, c *Client, host string, port int) error {
	defer up.Close()
	share := h2Share(p.Slots.open(c))
	r := &h2relay{p: p, ctx: ctx, c: c, up: up, host: host, port: port, streams: map[uint32]*h2stream{},
		share: share, stream: min(share/4, h2StreamWindow),
		over: make(chan struct{}), orMax: math.MaxUint32, told: math.MaxInt32,
		boxRecv: share, orRecv: h2DefaultWindow, orInit: h2DefaultWindow}
	r.cond = sync.NewCond(&r.mu)
	boxBR := bufio.NewReaderSize(box, 32<<10)
	r.box, r.or = newH2Side(box, boxBR, int(min(share, h2QueueMax))), newH2Side(up.conn, up.br, int(min(share, h2QueueMax)))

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
	r.or.send(func() error { _, err := r.or.bw.WriteString(http2.ClientPreface); return err })
	r.box.settings(http2.Setting{ID: http2.SettingMaxConcurrentStreams, Val: h2MaxStreams},
		http2.Setting{ID: http2.SettingInitialWindowSize, Val: uint32(r.stream)})
	r.box.windowUpdate(0, share-h2DefaultWindow)
	r.boxSettings(sf)
	r.idle = time.AfterFunc(h2IdleTimeout, r.idled)
	defer r.idle.Stop()

	var wg sync.WaitGroup
	run := func(what string, f func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok := false
			defer func() {
				if !ok {
					r.end(partingWrite)
				}
			}()
			defer survive(what)
			f()
			ok = true
		}()
	}
	run("an HTTP/2 writer", func() {
		if err := r.box.run(); err != nil {
			if err == errFlood {
				log.Printf("egress: HTTP/2 from a client for %s: the client %v", host, err)
			}
			r.end(partingWrite)
		}
	})
	run("an HTTP/2 writer", func() {
		if err := r.or.run(); err != nil {
			if err == errFlood {
				log.Printf("egress: HTTP/2 %s:%d: the site %v", host, port, err)
			}
			// It may have said why before it stopped listening.
			_ = r.or.conn.SetReadDeadline(time.Now().Add(partingWrite))
		}
	})
	run("an HTTP/2 client's reader", func() {
		_ = r.readBox()
		r.end(partingWrite)
	})
	run("an HTTP/2 origin's reader", func() { r.originGone(r.readOrigin()) })

	select {
	case <-r.over:
	case <-ctx.Done():
		r.end(partingWrite)
	}
	// The origin has nothing more to hear but the last frames, and the box
	// all that was left for it.
	select {
	case <-r.or.done:
	case <-time.After(time.Second):
	}
	_ = up.Close()
	<-r.box.done
	closeWrite(box)
	_ = box.SetReadDeadline(time.Now().Add(lingerFor))
	wg.Wait()
	return box.Close()
}

// end ends the relay: no stream goes on, and what is queued to either end is
// still written, each part within grace.
func (r *h2relay) end(grace time.Duration) {
	r.once.Do(func() {
		r.mu.Lock()
		r.closed = true
		for _, s := range r.streams {
			s.gone = true
			r.count(s)
			if s.pull != nil {
				s.pull.drop()
			}
		}
		clear(r.streams)
		r.pending = nil
		r.cond.Broadcast()
		r.mu.Unlock()
		r.or.close(partingWrite)
		r.box.close(grace)
		close(r.over)
	})
}

// idled ends a connection nobody has used for a while.
func (r *h2relay) idled() {
	r.mu.Lock()
	if r.closed || len(r.streams) > 0 {
		r.mu.Unlock()
		return
	}
	r.box.goAway(r.lastBoxID, http2.ErrCodeNo, nil)
	r.or.goAway(0, http2.ErrCodeNo, nil)
	r.mu.Unlock()
	r.end(partingWrite)
}

// idleFor is how long the connection may now go without a stream.
func (r *h2relay) idleFor() time.Duration {
	if r.leaving {
		return h2LeavingTimeout
	}
	return h2IdleTimeout
}

// until waits for ok, or the relay's end.
func (r *h2relay) until(ok func() bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for !ok() && !r.closed {
		r.cond.Wait()
	}
}

// readBox reads the box's frames until its connection ends.
func (r *h2relay) readBox() error {
	for {
		r.or.room()
		r.until(func() bool { return r.checkN <= r.share })
		f, err := r.box.fr.ReadFrame()
		if err != nil {
			var se http2.StreamError
			if errors.As(err, &se) {
				r.mu.Lock()
				if s := r.streams[se.StreamID]; s != nil {
					r.abort(s, &s.toBox, se.Code)
					r.abort(s, &s.toOr, http2.ErrCodeCancel)
					r.settle(s)
				}
				r.mu.Unlock()
				continue
			}
			return r.boxBroke(err)
		}
		switch f := f.(type) {
		case *http2.SettingsFrame:
			if !f.IsAck() {
				r.boxSettings(f)
			}
		case *http2.WindowUpdateFrame:
			r.boxWindow(f.StreamID, int64(f.Increment))
		case *http2.HeadersFrame:
			id, end := f.StreamID, f.StreamEnded()
			var prio *http2.PriorityParam
			if f.HasPriority() {
				pp := f.Priority
				prio = &pp
			}
			fields, tooBig, err := r.box.readFields(f)
			if err != nil {
				return r.boxBroke(err)
			}
			r.boxHeaders(id, fields, prio, end, tooBig)
		case *http2.DataFrame:
			if err := r.boxData(f); err != nil {
				return r.boxBroke(err)
			}
		case *http2.RSTStreamFrame:
			r.mu.Lock()
			if s := r.streams[f.StreamID]; s != nil {
				s.boxReset = true
				r.abort(s, &s.toOr, f.ErrCode)
				r.settle(s)
			}
			r.mu.Unlock()
		case *http2.PriorityFrame:
			id, pp := f.StreamID, f.PriorityParam
			r.or.send(func() error { return r.or.fr.WritePriority(id, pp) })
		case *http2.PriorityUpdateFrame:
			r.priority(f.PrioritizedStreamID, f.Priority)
		case *http2.PingFrame:
			if f.IsAck() {
				continue
			}
			r.mu.Lock()
			if r.orGone {
				r.box.ping(true, f.Data)
			} else {
				// The origin answers the box's ping, as it would have: a
				// browser asks so whether a connection is still any good.
				r.or.ping(false, f.Data)
			}
			r.mu.Unlock()
		case *http2.GoAwayFrame:
			r.or.goAway(f.LastStreamID, f.ErrCode, f.DebugData())
		case *http2.PushPromiseFrame:
			return r.boxBroke(http2.ConnectionError(http2.ErrCodeProtocol))
		}
	}
}

// boxBroke tells the box what of its own broke the connection, if it did.
func (r *h2relay) boxBroke(err error) error {
	var ce http2.ConnectionError
	if errors.As(err, &ce) {
		log.Printf("egress: HTTP/2 from a client for %s: %v", r.host, err)
		r.mu.Lock()
		r.box.goAway(min(r.lastBoxID, r.told), http2.ErrCode(ce), nil)
		r.mu.Unlock()
	}
	return err
}

// readOrigin reads the origin's frames until its connection ends, and says why
// it did.
func (r *h2relay) readOrigin() error {
	for {
		r.box.room()
		r.until(func() bool { return r.pullN <= 4*r.share })
		f, err := r.or.fr.ReadFrame()
		if err != nil {
			var se http2.StreamError
			if errors.As(err, &se) {
				r.mu.Lock()
				if s := r.streams[se.StreamID]; s != nil {
					log.Printf("egress: HTTP/2 %s:%d: the site broke the protocol on a stream: %v", r.host, r.port, se)
					r.abort(s, &s.toOr, se.Code)
					r.failAnswer(s, http2.ErrCodeProtocol)
				}
				r.mu.Unlock()
				continue
			}
			return r.originBroke(err)
		}
		switch f := f.(type) {
		case *http2.SettingsFrame:
			if !f.IsAck() {
				r.orSettings(f)
			}
		case *http2.WindowUpdateFrame:
			r.orWindow(f.StreamID, int64(f.Increment))
		case *http2.HeadersFrame:
			id, end := f.StreamID, f.StreamEnded()
			fields, tooBig, err := r.or.readFields(f)
			if err != nil {
				return r.originBroke(err)
			}
			r.orHeaders(id, fields, end, tooBig)
		case *http2.DataFrame:
			if err := r.orData(f); err != nil {
				return r.originBroke(err)
			}
		case *http2.RSTStreamFrame:
			r.orRST(f.StreamID, f.ErrCode)
		case *http2.PingFrame:
			if f.IsAck() {
				r.box.ping(true, f.Data)
			} else {
				r.or.ping(true, f.Data)
			}
		case *http2.GoAwayFrame:
			r.orGoAway(f)
		case *http2.PushPromiseFrame:
			// Push was turned off if the box's SETTINGS named it at all; an
			// origin that pushes anyway is turned down for that stream alone.
			id := f.PromiseID
			if _, _, err := r.or.readFields(f); err != nil {
				return r.originBroke(err)
			}
			r.or.reset(id, http2.ErrCodeRefusedStream)
		}
		// ALTSVC (HTTP/3, not carried), ORIGIN (other names on this
		// connection, which the box's certificate does not cover) and
		// unknown frames go no further.
	}
}

func (r *h2relay) originBroke(err error) error {
	var ce http2.ConnectionError
	if errors.As(err, &ce) {
		r.or.goAway(0, http2.ErrCode(ce), nil)
	}
	return err
}

// boxSettings applies a SETTINGS frame from the box and passes it on, with
// push turned off: what it lets the gateway send is what it lets the origin.
func (r *h2relay) boxSettings(f *http2.SettingsFrame) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var set []http2.Setting
	_ = f.ForeachSetting(func(s http2.Setting) error {
		v := s.Val
		switch s.ID {
		case http2.SettingEnablePush:
			s.Val = 0
		case http2.SettingInitialWindowSize:
			d := int64(v) - r.box.init
			r.box.init = int64(v)
			for _, st := range r.streams {
				st.toBox.win += d
				// Less is only what the origin may send once it has heard.
				st.orRecv += max(d, 0)
			}
		case http2.SettingHeaderTableSize:
			v = min(v, h2TableMax)
			s.Val = v
			r.box.send(func() error { r.box.enc.SetMaxDynamicTableSizeLimit(v); return nil })
			r.or.table.Store(v)
		}
		set = append(set, s)
		return nil
	})
	r.or.settings(set...)
	r.box.send(func() error { return r.box.fr.WriteSettingsAck() })
	r.flushAll(r.box)
}

// orSettings applies a SETTINGS frame from the origin.
func (r *h2relay) orSettings(f *http2.SettingsFrame) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_ = f.ForeachSetting(func(s http2.Setting) error {
		v := s.Val
		switch s.ID {
		case http2.SettingInitialWindowSize:
			d := int64(v) - r.or.init
			r.or.init = int64(v)
			for _, st := range r.streams {
				st.toOr.win += d
			}
		case http2.SettingHeaderTableSize:
			r.or.send(func() error { r.or.enc.SetMaxDynamicTableSizeLimit(v); return nil })
		case http2.SettingMaxConcurrentStreams:
			r.orMax = v
			r.box.settings(http2.Setting{ID: http2.SettingMaxConcurrentStreams, Val: min(v, h2StreamsCap)})
		}
		return nil
	})
	r.or.send(func() error { return r.or.fr.WriteSettingsAck() })
	r.flushAll(r.or)
	r.advance()
}

// flow is the direction of s that ends at side.
func (r *h2relay) flow(s *h2stream, side *h2side) *h2flow {
	if side == r.box {
		return &s.toBox
	}
	return &s.toOr
}

// flushAll sends what every stream has for side that it has room for, the
// streams in their order.
func (r *h2relay) flushAll(side *h2side) {
	ids := make([]uint32, 0, len(r.streams))
	for id, s := range r.streams {
		if f := r.flow(s, side); f.n > 0 {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		if s := r.streams[id]; s != nil {
			r.flush(s, r.flow(s, side))
		}
	}
}

// wake goes on with the streams that waited for side to take more at all, a
// frame of each in turn.
func (r *h2relay) wake(side *h2side) {
	list := side.waiting
	side.waiting = nil
	for len(list) > 0 {
		s := list[0]
		list = list[1:]
		f := r.flow(s, side)
		f.waiting = false
		if s.gone || f.closed() {
			continue
		}
		if side.win <= 0 {
			f.waiting = true
			side.waiting = append(side.waiting, s)
			continue
		}
		if r.step(s, f) && f.n > 0 {
			f.waiting = true
			list = append(list, s)
		} else {
			r.flush(s, f)
		}
	}
}

// step sends one frame of what f holds, as large as the windows let it be, and
// says whether it could.
func (r *h2relay) step(s *h2stream, f *h2flow) bool {
	if f.n == 0 || !f.head {
		return false
	}
	k := min(int64(len(f.q[0])), int64(h2Frame), f.win, f.to.win)
	if k <= 0 {
		if f.win > 0 && !f.waiting {
			f.waiting = true
			f.to.waiting = append(f.to.waiting, s)
		}
		return false
	}
	part := f.q[0][:k]
	if f.q[0] = f.q[0][k:]; len(f.q[0]) == 0 {
		f.q = f.q[1:]
	}
	f.n -= int(k)
	f.win -= k
	f.to.win -= k
	f.total += k
	f.fin = f.ended && f.n == 0 && len(f.trailers) == 0
	f.to.data(s.id, part, f.fin)
	switch {
	case f == &s.toOr:
		r.repay(s)
	case f.own:
		r.excess += k
		r.decodedN -= k
		r.cond.Broadcast()
	}
	return true
}

// flush sends what f holds as far as the windows go, then how it ends.
func (r *h2relay) flush(s *h2stream, f *h2flow) {
	if s.gone || f.dead {
		return
	}
	for r.step(s, f) {
	}
	if f.n > 0 {
		return
	}
	if f.ended && f.head && !f.fin {
		f.fin = true
		if len(f.trailers) > 0 {
			f.to.headers(s.id, f.trailers, true, nil)
			f.trailers = nil
			r.letFields(f)
		} else {
			f.to.data(s.id, nil, true)
		}
	}
	switch over := f.fin && (f == &s.toBox && s.boxEnded || f == &s.toOr && s.orEnded); {
	case over, f.ended && !f.fin, f == &s.toBox && s.pulling:
	case f.quiet:
		f.dead = true
	case f.rst != nil:
		f.dead = true
		f.to.reset(s.id, *f.rst)
	}
	r.settle(s)
}

// abort breaks off the direction f at once: what it holds is dropped, and the
// end it goes to told with code if it knows of the stream and still has it
// open.
func (r *h2relay) abort(s *h2stream, f *h2flow, code http2.ErrCode) {
	if f.dead {
		return
	}
	n := f.drop()
	f.trailers = nil
	r.letFields(f)
	f.dead = true
	if f == &s.toOr {
		s.raw, s.rawN, s.fields = nil, 0, nil
		r.repay(s)
		if s.opened && !s.orReset && !(f.fin && s.orEnded) {
			f.to.reset(s.id, code)
		}
		return
	}
	if f.own {
		r.decodedN -= int64(n)
	} else {
		r.creditOr(nil, n+s.down.held())
	}
	if s.pull != nil {
		r.unpull(nil, s.pull.drop())
	}
	r.cond.Broadcast()
	if !s.boxReset && !(f.fin && s.boxEnded) {
		f.to.reset(s.id, code)
	}
}

// settle forgets s once both ends are done with it.
func (r *h2relay) settle(s *h2stream) {
	if s.gone {
		return
	}
	boxDone := s.boxReset || s.toBox.dead || s.toBox.fin && s.boxEnded
	if s.boxReset && !s.toBox.dead {
		r.abort(s, &s.toBox, http2.ErrCodeCancel)
	}
	orDone := !s.opened && boxDone || s.opened && (s.orReset || s.toOr.dead || s.toOr.fin && s.orEnded)
	if s.opened && orDone && !s.counted {
		s.counted = true
		r.open--
		defer r.advance()
	}
	if !boxDone || !orDone {
		return
	}
	if !s.toOr.dead {
		// The origin was done with it before it was whole.
		s.toOr.drop()
		s.toOr.dead = true
		r.letFields(&s.toOr)
		r.repay(s)
	}
	r.letFields(&s.toBox)
	s.gone = true
	delete(r.streams, s.id)
	r.count(s)
	if !s.opened {
		// Those behind it may have waited for it.
		defer r.advance()
	}
	if len(r.streams) > 0 {
		return
	}
	if r.orGone {
		go r.end(halfOpen)
		return
	}
	r.idle.Reset(r.idleFor())
}

// count adds s to the traffic rows.
func (r *h2relay) count(s *h2stream) {
	if s.opened {
		r.look(s)
	} else {
		r.unsee(s)
	}
	if s.verdict != "block" {
		r.p.traffic(r.c, r.host, s.toOr.total, s.toBox.total, s.verdict)
	}
}

// repay gives the box back what of s's body is no longer held here, on the
// stream and on the connection. It goes by what is held, not by what was sent
// on: a stand-in and its value need not be of one length, and a window that
// lost the difference each time would close.
func (r *h2relay) repay(s *h2stream) {
	held := int64(0)
	if !s.toOr.dead {
		held = int64(s.rawN + s.toOr.n + s.up.held())
	}
	if s.waitN > held {
		r.waitN -= s.waitN - held
		s.waitN = held
	}
	if n := s.owed - held; n > 0 {
		s.owed = held
		r.creditBox(n)
	}
	n := s.unread - held
	if n <= 0 {
		return
	}
	s.unread = held
	if s.boxEnded || s.boxReset || s.gone {
		return
	}
	// Once enough has gathered to be worth a frame.
	if s.boxPend += n; s.boxPend >= r.stream/4 {
		r.box.windowUpdate(s.id, s.boxPend)
		s.boxRecv += s.boxPend
		s.boxPend = 0
	}
}

// creditBox gives the box back n bytes on the connection.
func (r *h2relay) creditBox(n int64) {
	if r.boxPend += n; r.boxPend >= r.share/4 {
		r.box.windowUpdate(0, r.boxPend)
		r.boxRecv += r.boxPend
		r.boxPend = 0
	}
}

// wait gives the connection back what is held of a request whose turn has not
// come: the request it waits for may need that window to end. What is held so
// is bounded, and the request that goes past is handed back for the box to
// make again. A box that kept to what the origin takes at once never has one.
func (r *h2relay) wait(s *h2stream) {
	if !s.ready || s.opened || s.gone || s.toOr.dead || s.owed == 0 {
		return
	}
	if r.waitN+s.owed > r.share {
		r.abort(s, &s.toOr, http2.ErrCodeCancel)
		r.abort(s, &s.toBox, http2.ErrCodeRefusedStream)
		r.settle(s)
		return
	}
	r.waitN += s.owed
	s.waitN += s.owed
	r.creditBox(s.owed)
	s.owed = 0
}

// holdFields counts fields, which f will have to keep a while, and says whether
// there is room for them: a connection may always hold one message's.
func (r *h2relay) holdFields(f *h2flow, fields []hpack.HeaderField) bool {
	n := int64(fieldBytes(fields))
	if r.fieldsN > 0 && r.fieldsN+n > r.share {
		return false
	}
	f.fieldsN += n
	r.fieldsN += n
	return true
}

func (r *h2relay) letFields(f *h2flow) {
	r.fieldsN -= f.fieldsN
	f.fieldsN = 0
}

// unpull takes n bytes of an answer as read by its decoder, or as never to be.
func (r *h2relay) unpull(s *h2stream, n int) {
	if n > 0 {
		r.pullN -= int64(n)
		r.creditOr(s, n)
		r.cond.Broadcast()
	}
}

// creditOr gives the origin back n bytes that never reach the box as they
// came, which the box therefore will not give back: padding, what came for a
// stream that is over, an answer the gateway decoded.
func (r *h2relay) creditOr(s *h2stream, n int) {
	if n == 0 || r.orGone {
		return
	}
	if r.orPend += int64(n); r.orPend >= max(r.orInit/4, 1) {
		r.or.windowUpdate(0, r.orPend)
		r.orRecv += r.orPend
		r.orPend = 0
	}
	if s == nil || s.gone || s.orEnded || s.orReset || s.toOr.dead {
		return
	}
	if s.orPend += int64(n); s.orPend >= max(r.box.init/4, 1) {
		r.or.windowUpdate(s.id, s.orPend)
		s.orRecv += s.orPend
		s.orPend = 0
	}
}

// boxWindow takes a WINDOW_UPDATE from the box: it may be sent that much more,
// and so may the gateway by the origin.
func (r *h2relay) boxWindow(id uint32, n int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id == 0 {
		r.box.win += n
		own := min(n, r.excess)
		r.excess -= own
		if n = min(n-own, h2MaxWindow-r.orRecv); n > 0 && !r.orGone {
			if r.lastBoxID == 0 {
				r.orInit += n
			}
			r.orRecv += n
			r.or.windowUpdate(0, n)
		}
		r.wake(r.box)
		return
	}
	s := r.streams[id]
	if s == nil {
		return
	}
	s.toBox.win += n
	if !s.toBox.own && !s.orEnded && !s.orReset && !s.toOr.dead {
		if n = min(n, h2MaxWindow-s.orRecv); n > 0 {
			s.orRecv += n
			if s.opened {
				r.or.windowUpdate(id, n)
			} else {
				s.credit += n
			}
		}
	}
	r.flush(s, &s.toBox)
}

func (r *h2relay) orWindow(id uint32, n int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id == 0 {
		r.or.win += n
		r.wake(r.or)
	} else if s := r.streams[id]; s != nil {
		s.toOr.win += n
		r.flush(s, &s.toOr)
	}
}

// priority passes on how urgent the box finds a stream, once the origin knows
// of it.
func (r *h2relay) priority(id uint32, value string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(value) > h2ShortField {
		return
	}
	if s := r.streams[id]; s != nil && !s.opened {
		s.prioUpdate = value
		return
	} else if s == nil && id <= r.lastBoxID {
		return
	}
	r.or.sendN(len(value)+1, func() error { return r.or.fr.WritePriorityUpdate(id, value) })
}

// boxHeaders takes a request's headers, or the trailers of one.
func (r *h2relay) boxHeaders(id uint32, fields []hpack.HeaderField, prio *http2.PriorityParam, end, tooBig bool) {
	r.mu.Lock()
	if s := r.streams[id]; s != nil {
		enough := false
		switch {
		case s.boxEnded || s.boxReset:
		case !end || tooBig || malformed(fields) || !s.toOr.dead && !r.holdFields(&s.toOr, fields):
			r.abort(s, &s.toBox, http2.ErrCodeProtocol)
			r.abort(s, &s.toOr, http2.ErrCodeCancel)
			r.settle(s)
		case s.toOr.dead:
			s.boxEnded = true
			r.settle(s)
		default:
			s.boxEnded = true
			s.toOr.trailers = fields
			enough = r.body(s, nil)
		}
		r.mu.Unlock()
		if enough {
			r.judge(s)
		}
		return
	}
	if r.closed || id%2 == 0 || id <= r.lastBoxID {
		// Of a stream that is over: what was on its way when it ended.
		r.mu.Unlock()
		return
	}
	r.lastBoxID = id
	if malformed(fields) {
		r.box.reset(id, http2.ErrCodeProtocol)
		r.mu.Unlock()
		return
	}
	s := &h2stream{id: id, fields: fields, prio: prio, endOnHeaders: end, boxEnded: end,
		toOr:  h2flow{to: r.or, win: r.or.init, ended: false},
		toBox: h2flow{to: r.box, win: r.box.init}, boxRecv: r.stream, orRecv: r.box.init}
	if r.orGone || id > r.told || len(r.streams) >= h2StreamsCap+h2StreamsOver || !r.holdFields(&s.toOr, fields) {
		r.box.reset(id, http2.ErrCodeRefusedStream)
		r.mu.Unlock()
		return
	}
	s.g = r.p.Guard()
	r.streams[id] = s
	r.pending = append(r.pending, s)
	r.idle.Stop()
	hold := !end && len(s.g.State.bot(r.c).surrogates) > 0
	r.mu.Unlock()
	if tooBig {
		r.mu.Lock()
		defer r.mu.Unlock()
		s.judged = true
		r.reply(s, http.StatusRequestHeaderFieldsTooLarge, "bad_request", "Silo network filter: the request's headers are too large.")
		return
	}
	if hold {
		// A stand-in in the body's start is better refused before anything
		// went out.
		time.AfterFunc(bodyHeadWait, func() {
			defer survive("an HTTP/2 request")
			r.judge(s)
		})
		return
	}
	r.judge(s)
}

// malformed reports a request no one may pass on (RFC 9113 §8.2.1): an origin
// that writes such fields out as HTTP/1.1 behind its door would read others.
func malformed(fields []hpack.HeaderField) bool {
	for _, f := range fields {
		if f.Name == "" || strings.ContainsAny(f.Value, "\x00\r\n") {
			return true
		}
		for i, c := range []byte(f.Name) {
			if c <= ' ' || c >= 0x7f || 'A' <= c && c <= 'Z' || c == ':' && i > 0 {
				return true
			}
		}
	}
	return false
}

// judge makes the verdict on s and, when it passes, lets it go out.
func (r *h2relay) judge(s *h2stream) {
	r.mu.Lock()
	if s.judged || s.gone {
		r.mu.Unlock()
		return
	}
	s.judged = true
	fields, body := s.fields, slices.Concat(s.raw...)
	r.mu.Unlock()

	var method, path, length string
	stray := ""
	for _, f := range fields {
		switch f.Name {
		case ":method":
			method = f.Value
		case ":path":
			path = f.Value
		case ":authority", "host":
			// One connection is for one origin: the box was handed a
			// certificate for this name alone, and the verdict judges it.
			if f.Value != "" {
				if ah, ap := hostPort(f.Value, r.port); ah != r.host || ap != r.port {
					stray = f.Value
				}
			}
		case "content-length":
			length = f.Value
		}
	}
	var v Verdict
	size := int64(len(body))
	if n, err := strconv.ParseInt(length, 10, 64); err == nil && n >= 0 {
		size = n
	}
	if stray == "" {
		v = s.g.Check(r.ctx, Request{Client: r.c, Host: r.host, Port: r.port, Proto: "https", Method: method,
			Path: path, Payload: payloadOf(method, path, fieldText(fields), body), Size: size, Secure: true, Addrs: r.up.addrs()})
	}
	switch {
	case v.Block:
		r.p.reportVerdict(r.c, r.host, v, 0, 0)
	case v.Flag:
		r.p.reportVerdict(r.c, r.host, v, size, 0)
	}

	b := s.g.State.bot(r.c)
	swapHost := b.surrogateHost(r.host)
	out := fields
	if swapHost {
		out = make([]hpack.HeaderField, 0, len(fields))
		for _, f := range fields {
			if f.Name == "accept-encoding" || f.Name == "te" {
				// The answer is read for the real value, which a compressed
				// body would hide; ask for it plain.
				continue
			}
			if !f.IsPseudo() {
				f.Value = b.swapHeader(f.Value, r.host)
			}
			out = append(out, f)
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if s.gone {
		return
	}
	s.method, s.judge0, s.size = method, len(body), max(size, int64(len(body)))
	if len(path) <= h2ShortField {
		s.path = path
	}
	switch {
	case stray != "":
		r.reply(s, http.StatusMisdirectedRequest, "misdirected", "Silo network filter: this connection is for "+r.host+"; "+stray+" needs a connection of its own.")
		return
	case v.Block:
		s.verdict = "block"
		r.p.traffic(r.c, r.host, 0, 0, "block")
		r.reply(s, http.StatusForbidden, v.Reason, blockText(v.Detail))
		return
	}
	s.verdict = verdictName(v)
	s.fields, s.swapHost, s.up = out, swapHost, newRewriter(b.bodySwaps(r.host, true))
	s.ready = true
	for len(s.raw) > 0 {
		p := s.raw[0]
		s.raw, s.rawN = s.raw[1:], s.rawN-len(p)
		if r.upload(s, p, false); s.gone || s.toOr.dead {
			return
		}
	}
	if s.boxEnded && !s.endOnHeaders {
		if r.upload(s, nil, true); s.gone || s.toOr.dead {
			return
		}
	}
	r.advance()
	r.wait(s)
}

// fieldText is a header list as the shape checks read it.
func fieldText(fields []hpack.HeaderField) string {
	var b strings.Builder
	for _, f := range fields {
		if f.IsPseudo() {
			continue
		}
		b.WriteString(f.Name)
		b.WriteString(": ")
		b.WriteString(f.Value)
		b.WriteByte('\n')
	}
	return b.String()
}

// advance sends the requests whose turn has come to the origin, as many as it
// takes at once.
func (r *h2relay) advance() {
	for len(r.pending) > 0 && !r.closed && !r.orGone {
		s := r.pending[0]
		if !s.gone && !s.replied && !s.boxReset && !s.toOr.dead && s.id <= r.told {
			if !s.ready || r.open >= int(min(r.orMax, math.MaxInt32)) {
				return
			}
			s.opened, s.toOr.head = true, true
			r.open++
			s.toOr.fin = s.endOnHeaders
			r.or.headers(s.id, s.fields, s.endOnHeaders, s.prio)
			if s.prioUpdate != "" {
				id, value := s.id, s.prioUpdate
				r.or.sendN(len(value)+1, func() error { return r.or.fr.WritePriorityUpdate(id, value) })
			}
			if s.credit > 0 {
				r.or.windowUpdate(s.id, s.credit)
			}
		}
		r.pending = r.pending[1:]
		s.fields, s.prioUpdate = nil, ""
		r.letFields(&s.toOr)
		if s.opened {
			r.flush(s, &s.toOr)
		}
	}
}

// boxData takes a part of a request's body.
func (r *h2relay) boxData(f *http2.DataFrame) error {
	n := int64(f.Length)
	data := slices.Clone(f.Data())
	r.mu.Lock()
	if r.boxRecv -= n; r.boxRecv < 0 {
		r.mu.Unlock()
		return http2.ConnectionError(http2.ErrCodeFlowControl)
	}
	s := r.streams[f.StreamID]
	if s == nil || s.boxEnded || s.boxReset || s.toOr.dead {
		// For a stream that is over; its bytes are given back at once.
		if s != nil && f.StreamEnded() {
			s.boxEnded = true
			r.settle(s)
		}
		r.creditBox(n)
		r.mu.Unlock()
		return nil
	}
	if s.boxRecv -= n; s.boxRecv < 0 {
		r.creditBox(n)
		r.abort(s, &s.toBox, http2.ErrCodeFlowControl)
		r.abort(s, &s.toOr, http2.ErrCodeCancel)
		r.settle(s)
		r.mu.Unlock()
		return nil
	}
	s.owed += n
	s.unread += n
	s.boxEnded = f.StreamEnded()
	enough := r.body(s, data)
	r.repay(s)
	r.mu.Unlock()
	if enough {
		r.judge(s)
	}
	return nil
}

// body takes a part of s's body, or its end (boxEnded), and says whether what
// is held back of it is enough for the verdict it waits for.
func (r *h2relay) body(s *h2stream, p []byte) (enough bool) {
	if s.ready {
		r.upload(s, p, s.boxEnded)
		r.wait(s)
		return false
	}
	s.raw = addPart(s.raw, p)
	s.rawN += len(p)
	return s.boxEnded || s.rawN >= payloadCap/2
}

// upload passes a part of s's body on, end with the last.
func (r *h2relay) upload(s *h2stream, p []byte, end bool) {
	r.see(s, p)
	b := s.g.State.bot(r.c)
	leaked := ""
	if s.up != nil {
		p = s.up.push(p, end)
		leaked = s.up.leaked
	}
	if end {
		for i, f := range s.toOr.trailers {
			if name, _ := b.leak(f.Value, r.host, true); name != "" {
				leaked = name
			}
			s.toOr.trailers[i].Value = b.swapHeader(f.Value, r.host)
		}
	}
	if leaked != "" {
		r.leak(s, leaked)
		return
	}
	s.toOr.push(p)
	s.toOr.ended = s.toOr.ended || end
	if end {
		r.look(s)
	}
	r.flush(s, &s.toOr)
}

// see keeps p for the shape checks, which are made as soon as their share of
// the body is there, or when too much is kept on this connection.
func (r *h2relay) see(s *h2stream, p []byte) {
	if s.shaped || s.verdict != "" {
		return
	}
	k := min(len(p), payloadCap-len(s.seen))
	s.seen = append(s.seen, p[:k]...)
	if r.seenN += int64(k); len(s.seen) >= payloadCap || r.seenN > r.share {
		r.shapes(s)
	}
}

// unsee lets go of what see kept.
func (r *h2relay) unsee(s *h2stream) []byte {
	seen := s.seen
	s.seen, s.shaped = nil, true
	r.seenN -= int64(len(seen))
	return seen
}

// shapes makes the shape checks on what is there of a body past what the
// verdict saw. They only ever flag, so the body does not wait for them, but
// the box's next frame does once enough are being made.
func (r *h2relay) shapes(s *h2stream) {
	if s.shaped {
		return
	}
	seen := r.unsee(s)
	if len(seen) <= s.judge0 {
		return
	}
	n, g, sent := int64(len(seen)), s.g, s.toOr.total+int64(s.toOr.n)
	r.checkN += n
	go func() {
		defer func() {
			r.mu.Lock()
			r.checkN -= n
			r.cond.Broadcast()
			r.mu.Unlock()
		}()
		defer survive("an upload's checks")
		if v := g.CheckPayload(r.c, r.host, string(seen)); v.Flag {
			r.p.reportVerdict(r.c, r.host, v, sent, 0)
		}
	}()
}

// look makes what checks are left once all of the body that will come is there.
func (r *h2relay) look(s *h2stream) {
	if s.added || s.endOnHeaders {
		return
	}
	s.added = true
	r.shapes(s)
	// The upload budget has what the request said it would send.
	sent := s.toOr.total + int64(s.toOr.n)
	if sent <= s.size {
		return
	}
	if v := s.g.Uploaded(r.c, r.host, sent-s.size); v.Flag {
		r.p.reportVerdict(r.c, r.host, v, sent, 0)
	}
}

// leak ends a request in whose body a stand-in turned up that may not go to
// this origin.
func (r *h2relay) leak(s *h2stream, name string) {
	v := Verdict{Block: true, Reason: "surrogate_leak", Detail: "secret " + name + " tried to leave to " + r.host}
	r.p.reportVerdict(r.c, r.host, v, s.toOr.total, 0)
	r.p.traffic(r.c, r.host, s.toOr.total, 0, "block")
	s.verdict = "block"
	r.reply(s, http.StatusForbidden, v.Reason, blockText(v.Detail))
}

// reply answers s from the gateway itself (a block, a failure) and ends it. Of
// a request the origin was already answering only the reset is left.
func (r *h2relay) reply(s *h2stream, status int, reason, msg string) {
	if s.gone || s.replied {
		return
	}
	s.replied = true
	r.abort(s, &s.toOr, http2.ErrCodeCancel)
	f := &s.toBox
	if f.head || f.closed() {
		r.abort(s, f, http2.ErrCodeCancel)
		r.settle(s)
		r.advance()
		return
	}
	body := []byte(msg + "\n")
	f.head, f.own = true, true
	r.box.headers(s.id, []hpack.HeaderField{
		{Name: ":status", Value: strconv.Itoa(status)},
		{Name: "content-type", Value: "text/plain; charset=utf-8"},
		{Name: "cache-control", Value: "no-store"},
		{Name: "x-silo-filter", Value: reason},
		{Name: "content-length", Value: strconv.Itoa(len(body))},
	}, false, nil)
	f.push(body)
	r.decodedN += int64(len(body))
	f.ended = true
	// The box may still be sending a body nobody will read.
	code := http2.ErrCodeNo
	f.rst = &code
	r.flush(s, f)
	r.advance()
}

// orHeaders takes the origin's headers for a stream: an interim answer, the
// answer, or its trailers.
func (r *h2relay) orHeaders(id uint32, fields []hpack.HeaderField, end, tooBig bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.streams[id]
	if s == nil || !s.opened || s.orEnded || s.orReset || s.toOr.dead || s.toBox.closed() {
		return
	}
	out := r.answerFields(fields, s)
	if s.answered {
		s.orEnded = true
		if tooBig || !r.holdFields(&s.toBox, out) {
			r.failAnswer(s, http2.ErrCodeProtocol)
			return
		}
		s.toBox.trailers = out
		r.answerPart(s, nil)
		return
	}
	status, ctype := "", ""
	var encs []string
	for _, f := range out {
		switch f.Name {
		case ":status":
			status = f.Value
		case "content-type":
			ctype = f.Value
		case "content-encoding":
			for _, e := range strings.Split(f.Value, ",") {
				if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
					encs = append(encs, e)
				}
			}
		}
	}
	if tooBig {
		r.reply(s, http.StatusBadGateway, "bad_answer", "Silo network filter: "+r.host+" answered with headers larger than the filter takes. This is the site's doing; the filter itself is working.")
		return
	}
	if len(status) == 3 && status[0] == '1' && !end {
		r.box.headers(id, out, false, nil)
		return
	}
	s.answered, s.orEnded = true, end
	if s.swapHost && !end && s.method != http.MethodHead {
		if unread := unknownEncoding(encs); unread != "" {
			r.reply(s, http.StatusBadGateway, "bad_answer", "Silo network filter: "+r.host+" answered in an encoding the filter cannot read ("+unread+"), so the answer cannot be passed on.")
			return
		}
		b := s.g.State.bot(r.c)
		s.down = newRewriter(b.backSwaps())
		pull := newPullBuf(func(n int) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.unpull(s, n)
		})
		if body := decoded(encs, pull); body != io.Reader(pull) {
			out = slices.DeleteFunc(out, func(f hpack.HeaderField) bool {
				return f.Name == "content-encoding" || f.Name == "content-length"
			})
			s.pull, s.pulling, s.toBox.own = pull, true, true
			go r.decode(s, pull, body)
		}
	}
	s.toBox.head, s.toBox.fin = true, end
	r.box.headers(id, out, end, nil)
	if end {
		r.settle(s)
		return
	}
	s.sniff = &sniffer{contentType: ctype, judge: func(head []byte, ct string) {
		if v := s.g.CheckResponse(r.c, r.host, head, ct); v.Flag {
			r.p.reportVerdict(r.c, r.host, v, 0, 0)
		}
	}}
}

// answerFields is an answer's headers as the box gets them: no Alt-Svc (HTTP/3
// is not carried), and the real value of a surrogate written back over.
func (r *h2relay) answerFields(fields []hpack.HeaderField, s *h2stream) []hpack.HeaderField {
	b := s.g.State.bot(r.c)
	out := fields[:0]
	for _, f := range fields {
		if f.Name == "alt-svc" {
			continue
		}
		if s.swapHost {
			f.Value = b.swapBack(f.Value)
		}
		out = append(out, f)
	}
	return out
}

// orData takes a part of an answer's body.
func (r *h2relay) orData(f *http2.DataFrame) error {
	n := int64(f.Length)
	data := slices.Clone(f.Data())
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.orRecv -= n; r.orRecv < 0 {
		return http2.ConnectionError(http2.ErrCodeFlowControl)
	}
	s := r.streams[f.StreamID]
	if s == nil || s.orEnded || s.orReset || s.toOr.dead || s.toBox.dead {
		r.creditOr(nil, int(n))
		return nil
	}
	if s.orRecv -= n; s.orRecv < 0 || !s.answered {
		code := http2.ErrCodeFlowControl
		if !s.answered {
			code = http2.ErrCodeProtocol
		}
		r.creditOr(nil, int(n))
		r.abort(s, &s.toOr, code)
		r.failAnswer(s, http2.ErrCodeProtocol)
		return nil
	}
	r.creditOr(s, int(n)-len(data))
	s.orEnded = f.StreamEnded()
	r.answerPart(s, data)
	return nil
}

// answerPart passes a part of an answer on, or its end (orEnded).
func (r *h2relay) answerPart(s *h2stream, p []byte) {
	if s.pull != nil {
		var err error
		if s.orEnded {
			err = io.EOF
		}
		if s.pull.write(p, err) {
			r.pullN += int64(len(p))
		} else {
			r.creditOr(s, len(p))
		}
		if !s.pulling {
			// The decoder was done before the origin was: an encoding has its
			// own end.
			r.settle(s)
		}
		return
	}
	r.download(s, p, s.orEnded)
}

// download sends the box a part of an answer, end with the last.
func (r *h2relay) download(s *h2stream, p []byte, end bool) {
	if s.sniff != nil {
		if s.sniff.add(p); end {
			s.sniff.end()
		}
	}
	if s.down != nil {
		n := s.down.held() + len(p)
		p = s.down.push(p, end)
		// What the box gives back is what it got: the origin is owed the rest,
		// or was given too much.
		switch n -= len(p) + s.down.held(); {
		case s.toBox.own:
		case n > 0:
			r.creditOr(s, n)
		case n < 0:
			r.excess -= int64(n)
		}
	}
	s.toBox.push(p)
	if s.toBox.own {
		r.decodedN += int64(len(p))
	}
	s.toBox.ended = s.toBox.ended || end
	r.flush(s, &s.toBox)
}

// h2DecodeAhead is how much of a decoded answer may wait for the box, and all of
// a connection's together at most its share; but each may have one part wait,
// so none waits on another.
const h2DecodeAhead = 1 << 20

// decode reads an answer that came encoded although it was asked not to be,
// where it must be read for a secret's real value.
func (r *h2relay) decode(s *h2stream, pull *pullBuf, body io.Reader) {
	ok := false
	defer func() {
		if !ok {
			r.end(partingWrite)
		}
	}()
	defer survive("an answer's decoding")
	for more := true; more; {
		buf := make([]byte, h2Frame)
		n, err := body.Read(buf)
		more = err == nil
		r.mu.Lock()
		for s.toBox.n > 0 && (s.toBox.n > h2DecodeAhead || r.decodedN > r.share) && !s.gone && !s.toBox.dead {
			r.cond.Wait()
		}
		if s.gone || s.toBox.dead {
			r.mu.Unlock()
			break
		}
		s.pulling = more
		if r.download(s, buf[:n], err == io.EOF); !more && err != io.EOF {
			r.abort(s, &s.toOr, http2.ErrCodeCancel)
			r.failAnswer(s, http2.ErrCodeInternal)
		}
		r.mu.Unlock()
	}
	// What the encoding had no use for.
	r.mu.Lock()
	r.unpull(s, pull.drop())
	r.mu.Unlock()
	ok = true
}

// failAnswer breaks an answer off with code, once the box has what came of it.
func (r *h2relay) failAnswer(s *h2stream, code http2.ErrCode) {
	if s.toBox.rst == nil && !s.toBox.quiet {
		s.toBox.rst = &code
	}
	if s.pulling {
		s.pull.write(nil, io.ErrUnexpectedEOF)
		return
	}
	r.flush(s, &s.toBox)
}

// orRST takes the origin's reset of a stream. After a whole answer it only says
// that the rest of the request is not wanted; the answer is the box's.
func (r *h2relay) orRST(id uint32, code http2.ErrCode) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.streams[id]
	if s == nil || !s.opened || s.orReset {
		return
	}
	s.orReset = true
	r.abort(s, &s.toOr, code)
	switch {
	case s.replied:
		r.settle(s)
	case s.orEnded && s.boxEnded:
		r.settle(s)
	case s.orEnded:
		s.toBox.rst = &code
		r.flush(s, &s.toBox)
	default:
		// The code goes on as it is: REFUSED_STREAM has the box ask again,
		// HTTP_1_1_REQUIRED has it ask in HTTP/1.1. Any other is an error on
		// the page, and one a site makes now and then for no lasting reason
		// (a backend that went away under the request), so a request that
		// does no harm made twice is handed back as refused the first time.
		to := code
		if code != http2.ErrCodeRefusedStream && code != http2.ErrCodeHTTP11Required && r.onceMore(s) {
			to = http2.ErrCodeRefusedStream
		}
		log.Printf("egress: HTTP/2 %s:%d: the site reset a request (%s, answered %t), passed on as %s", r.host, r.port, code, s.answered, to)
		r.failAnswer(s, to)
	}
}

// onceMore reports whether s, broken off by the origin, is one the box may be
// asked to make again: nothing came of it, it changes nothing, and it was not
// asked before.
func (r *h2relay) onceMore(s *h2stream) bool {
	if s.answered || !harmless(s.method) || s.path == "" || r.again[s.path] || len(r.again) >= h2MaxStreams {
		return false
	}
	if r.again == nil {
		r.again = map[string]bool{}
	}
	r.again[s.path] = true
	return true
}

// inOrder are the streams in the order the box opened them.
func (r *h2relay) inOrder() []*h2stream {
	out := make([]*h2stream, 0, len(r.streams))
	for _, s := range r.streams {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b *h2stream) int { return int(a.id) - int(b.id) })
	return out
}

// orGoAway passes on that the origin takes no more streams. Those past the last
// it took up are the box's to make again, elsewhere, and it knows so from the
// same frame; the others go on. That holds whatever the origin's reason was
// (RFC 9113 §6.8), but a browser makes them again only when there was none and
// shows an error otherwise, so the reason stays in the log. HTTP_1_1_REQUIRED
// is the one it has to be told.
func (r *h2relay) orGoAway(f *http2.GoAwayFrame) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.leaving = true
	r.told = min(r.told, f.LastStreamID)
	code := f.ErrCode
	if code != http2.ErrCodeNo {
		log.Printf("egress: HTTP/2 %s:%d: the site ends the connection (%s %q) after stream %d of %d, %d open", r.host, r.port, code, f.DebugData(), f.LastStreamID, r.lastBoxID, len(r.streams))
		if code != http2.ErrCodeHTTP11Required {
			code = http2.ErrCodeNo
		}
	}
	r.box.goAway(r.told, code, f.DebugData())
	for _, s := range r.inOrder() {
		if s.id > r.told {
			s.orReset, s.boxReset = true, true
			r.abort(s, &s.toOr, http2.ErrCodeCancel)
			r.settle(s)
		}
	}
	if len(r.streams) == 0 {
		r.idle.Reset(r.idleFor())
	}
}

// originGone takes the end of the origin's connection. What it answered in full
// is delivered first. A request it never took up, or one that does no harm made
// twice and got no answer, is handed back as refused, which a client meets by
// making it again on a new connection. What is left can only break: the box's
// connection ends as the origin's did.
func (r *h2relay) originGone(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.orGone || r.closed {
		return
	}
	r.orGone = true
	r.told = min(r.told, r.lastBoxID)
	r.box.goAway(r.told, http2.ErrCodeNo, nil)
	broke := 0
	for _, s := range r.inOrder() {
		if s.gone {
			continue
		}
		whole := s.orEnded || s.replied
		s.orReset = true
		r.abort(s, &s.toOr, http2.ErrCodeCancel)
		code := http2.ErrCodeRefusedStream
		switch {
		case whole:
			if code = http2.ErrCodeNo; !s.boxEnded && s.toBox.rst == nil {
				s.toBox.rst = &code
			}
		case !s.opened || !s.answered && harmless(s.method):
			s.toBox.rst = &code
		default:
			broke++
			s.toBox.quiet = true
		}
		if s.pulling && !whole {
			s.pull.write(nil, io.ErrUnexpectedEOF)
		}
		r.flush(s, &s.toBox)
	}
	if broke > 0 || (!errors.Is(err, io.EOF) && !staleConn(err)) {
		log.Printf("egress: HTTP/2 %s:%d: the connection ended with %d answers unfinished: %s", r.host, r.port, broke, plainErr(err))
	}
	if len(r.streams) == 0 {
		go r.end(halfOpen)
		return
	}
	time.AfterFunc(halfOpen, func() { r.end(partingWrite) })
}

// harmless reports a method that asks for something and changes nothing, so
// that asking twice is the same as once.
func harmless(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

// blockText is the words of a block the gateway answers with.
func blockText(detail string) string {
	msg := "Blocked by the Silo network filter."
	if detail != "" {
		msg += " " + detail
	}
	return msg
}
