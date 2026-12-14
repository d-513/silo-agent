package egress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"sync"
	"time"
)

// DNS over TCP, for the resolvers that are better asked so. Many limit how
// often one address may ask over UDP (a home router's does, and to it the
// gateway is one client however many Bots it serves): past the limit they drop
// some questions and answer the rest with an empty answer marked as cut short,
// which says "ask over TCP". A client that asks again over UDP only digs itself
// in deeper, and every name of a page waits for it. One connection kept open
// carries all the questions instead (RFC 7766), which also costs the routers
// on the way one place in their tables and not one per question.
const (
	// streamFor is how long a resolver goes on being asked over TCP first,
	// once that was found to be the better way.
	streamFor = 30 * time.Minute
	// noStreamFor is how long one that does not take TCP is not asked so.
	noStreamFor = 5 * time.Minute
	// streamIdle closes a connection nothing is asked over: resolvers close
	// theirs after about as long.
	streamIdle = 10 * time.Second
	streamDial = 3 * time.Second
	// streamMax is how many questions one connection carries at once: half
	// the ids there are.
	streamMax = 1 << 15
)

var (
	// errNoStream is a resolver that takes no connection.
	errNoStream = errors.New("egress: no DNS connection")
	// errStreamEnded is a connection that ended before an answer came: the
	// question is asked again on another.
	errStreamEnded = errors.New("egress: the DNS connection ended")
	errStreamFull  = errors.New("egress: too many questions on one DNS connection")
)

// dnsStream is the connection kept open to one resolver.
type dnsStream struct {
	mu  sync.Mutex
	cur *dnsConn
}

// dnsConn carries any number of questions at once, answered in any order.
type dnsConn struct {
	// ready is closed once conn or err is set, gone when the connection
	// ended.
	ready, gone chan struct{}
	conn        net.Conn
	err         error

	write sync.Mutex

	mu      sync.Mutex
	waiting map[uint16]chan []byte
	ended   bool
	heard   time.Time // when anything last came
	idle    *time.Timer
}

type dialFunc func(ctx context.Context) (net.Conn, error)

// ask sends one question, packed in q, and returns the answer to it, whose id
// is the question's. alone has it take a connection of its own.
func (s *dnsStream) ask(ctx context.Context, dial dialFunc, q []byte, alone bool) ([]byte, error) {
	if !alone {
		b, err := s.shared(dial).ask(ctx, q)
		if !errors.Is(err, errStreamEnded) {
			return b, err
		}
		// Closed under the question: for having sat idle, or by a server
		// that answers one question a connection.
	}
	c := newDNSConn(dial)
	defer c.end()
	return c.ask(ctx, q)
}

func (s *dnsStream) shared(dial dialFunc) *dnsConn {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == nil || s.cur.over() {
		s.cur = newDNSConn(dial)
	}
	return s.cur
}

func newDNSConn(dial dialFunc) *dnsConn {
	c := &dnsConn{ready: make(chan struct{}), gone: make(chan struct{}), waiting: map[uint16]chan []byte{}}
	go func() {
		defer c.end()
		defer survive("a DNS connection")
		// It is nobody's own: whoever asked first may give up on it.
		ctx, cancel := context.WithTimeout(context.Background(), streamDial)
		conn, err := dial(ctx)
		cancel()
		c.mu.Lock()
		if c.conn = conn; err != nil {
			c.err = fmt.Errorf("%w: %w", errNoStream, err)
		}
		if err == nil && c.ended {
			conn.Close()
		}
		c.idle = time.AfterFunc(streamIdle, c.unused)
		c.mu.Unlock()
		close(c.ready)
		if err == nil {
			c.read()
		}
	}()
	return c
}

func (c *dnsConn) over() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ended
}

// unused closes a connection that carries no question.
func (c *dnsConn) unused() {
	c.mu.Lock()
	idle := len(c.waiting) == 0
	c.mu.Unlock()
	if idle {
		c.end()
	}
}

func (c *dnsConn) end() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		return
	}
	c.ended = true
	if c.conn != nil {
		c.conn.Close()
	}
	if c.idle != nil {
		c.idle.Stop()
	}
	close(c.gone)
}

// read hands each answer to who waits for it, until the connection ends.
func (c *dnsConn) read() {
	var l [2]byte
	for {
		if _, err := io.ReadFull(c.conn, l[:]); err != nil {
			return
		}
		b := make([]byte, int(l[0])<<8|int(l[1]))
		if _, err := io.ReadFull(c.conn, b); err != nil || len(b) < 2 {
			return
		}
		id := uint16(b[0])<<8 | uint16(b[1])
		c.mu.Lock()
		c.heard = time.Now()
		if got := c.waiting[id]; got != nil {
			delete(c.waiting, id)
			got <- b
		}
		if len(c.waiting) == 0 && !c.ended {
			c.idle.Reset(streamIdle)
		}
		c.mu.Unlock()
	}
}

func (c *dnsConn) ask(ctx context.Context, q []byte) ([]byte, error) {
	select {
	case <-c.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if c.err != nil {
		return nil, c.err
	}
	begin := time.Now()
	got := make(chan []byte, 1)
	c.mu.Lock()
	if c.ended {
		c.mu.Unlock()
		return nil, errStreamEnded
	}
	if len(c.waiting) >= streamMax {
		c.mu.Unlock()
		return nil, errStreamFull
	}
	id := uint16(rand.Uint32())
	for c.waiting[id] != nil {
		id++
	}
	c.waiting[id] = got
	c.idle.Stop()
	c.mu.Unlock()

	// The id is the connection's to give: two questions on it must not
	// share one.
	m := append([]byte{byte(len(q) >> 8), byte(len(q))}, q...)
	m[2], m[3] = byte(id>>8), byte(id)
	c.write.Lock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(silentAfter))
	_, err := c.conn.Write(m)
	c.write.Unlock()
	if err != nil {
		c.end()
	}
	select {
	case b := <-got:
		return own(b, q), nil
	case <-c.gone:
		select {
		case b := <-got:
			return own(b, q), nil
		default:
		}
		return nil, errStreamEnded
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.waiting, id)
		dead := time.Since(begin) >= silentAfter && c.heard.Before(begin)
		if len(c.waiting) == 0 && !c.ended {
			c.idle.Reset(streamIdle)
		}
		c.mu.Unlock()
		if dead {
			// Nothing came over it at all meanwhile: it leads nowhere any
			// more, and the next question should not go the same way.
			c.end()
		}
		return nil, ctx.Err()
	}
}

// own gives an answer the id its question was packed with.
func own(b, q []byte) []byte {
	b[0], b[1] = q[0], q[1]
	return b
}
