package egress

import (
	"bufio"
	"errors"
	"io"
	"log"
	"net"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	// halfOpen is how long a tunnel whose one side is done may go on without
	// a word from the other.
	halfOpen = 2 * time.Minute
	// lingerFor and lingerBytes bound what is still taken from a box whose
	// connection the gateway ends, so the last answer is not lost to a reset.
	lingerFor   = 2 * time.Second
	lingerBytes = 1 << 20
	// partingWrite bounds the last words written to a connection.
	partingWrite = 5 * time.Second
)

// wire reads a connection through a buffer, and says before it waits on the
// connection for more. Whoever passes on what it reads lets go of what it holds
// then: nothing that came for one end may wait for the other to say more, or a
// page listening to a stream would always be one event behind.
type wire struct {
	*bufio.Reader
	src    io.Reader
	before func()
}

func newWire(src io.Reader, size int) *wire {
	w := &wire{src: src}
	w.Reader = bufio.NewReaderSize(wireSource{w}, size)
	return w
}

type wireSource struct{ w *wire }

func (s wireSource) Read(p []byte) (int, error) {
	if s.w.before != nil {
		s.w.before()
	}
	return s.w.src.Read(p)
}

// splice copies both ways until both sides are done, half-closing as it goes.
func splice(src io.Reader, client net.Conn, up net.Conn) (sent, down int64) {
	return spliceRW(src, client, up, up)
}

// spliceRW is splice with each side's reader given: what a buffered reader
// already holds must not be lost.
//
// A side that is done (it closed its half) leaves the other to finish, as
// protocols that half-close need, but not for ever: one that says nothing more
// for halfOpen is given up. A side that broke ends the tunnel at once, or the
// other would go on talking to nobody.
func spliceRW(clientR io.Reader, client net.Conn, upR io.Reader, up net.Conn) (sent, down int64) {
	out := &half{src: clientR, from: client, to: up}
	in := &half{src: upR, from: up, to: client}
	out.other, in.other = in, out
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer survive("a tunnel")
		in.run()
	}()
	out.run()
	<-done
	return out.n, in.n
}

// half is one direction of a tunnel.
type half struct {
	src      io.Reader
	from, to net.Conn
	other    *half
	n        int64
	// parting is set once the other direction ended.
	parting atomic.Bool
}

func (h *half) run() {
	clean := false
	defer func() {
		if !clean {
			_ = h.from.Close()
			_ = h.to.Close()
			return
		}
		h.other.parting.Store(true)
		_ = h.to.SetReadDeadline(time.Now().Add(halfOpen))
		closeWrite(h.to)
	}()
	buf := make([]byte, 32<<10)
	for {
		n, err := h.src.Read(buf)
		if n > 0 {
			if _, werr := h.to.Write(buf[:n]); werr != nil {
				return
			}
			h.n += int64(n)
			if h.parting.Load() {
				_ = h.from.SetReadDeadline(time.Now().Add(halfOpen))
			}
		}
		if err != nil {
			clean = err == io.EOF
			return
		}
	}
}

// closeWrite tells the other end nothing more is coming: for TLS its closing
// alert, then the end of the stream.
func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
	if nc, ok := c.(interface{ NetConn() net.Conn }); ok {
		closeWrite(nc.NetConn())
	}
}

// hangUp ends a connection with the box once it is done with. A close with
// bytes still unread is a reset, which can overtake the answer on its way: so
// the box is told there is no more, what it was still sending is taken for a
// moment, and then the connection goes. cut ends it without the TLS closing
// alert, which is how a client tells an answer that broke off from one that
// ended; reset drops it at once, for an answer whose only end is the
// connection's.
func hangUp(conn net.Conn, cut, reset bool) {
	raw := conn
	for {
		nc, ok := raw.(interface{ NetConn() net.Conn })
		if !ok {
			break
		}
		raw = nc.NetConn()
	}
	if reset {
		if tc, ok := raw.(*net.TCPConn); ok {
			_ = tc.SetLinger(0)
		}
		_ = raw.Close()
		return
	}
	_ = raw.SetWriteDeadline(time.Now().Add(partingWrite))
	if cut {
		closeWrite(raw)
	} else {
		closeWrite(conn)
	}
	_ = raw.SetReadDeadline(time.Now().Add(lingerFor))
	_, _ = io.Copy(io.Discard, io.LimitReader(raw, lingerBytes))
	_ = raw.Close()
}

// serveConns accepts connections on ln until it is closed, running each through
// serve. Accept fails for passing reasons too (a client gone between the
// handshake and the accept, the process out of descriptors for a moment), and
// one of those must not take every Bot's network with it.
func serveConns(done <-chan struct{}, ln net.Listener, what string, serve func(net.Conn)) error {
	wait := time.Duration(0)
	for {
		conn, err := ln.Accept()
		if err != nil {
			if goOn(done, err, what, &wait) {
				continue
			}
			return err
		}
		wait = 0
		go func() {
			defer conn.Close()
			defer survive(what)
			serve(conn)
		}()
	}
}

// goOn reports whether a listener that failed with err should try again, and
// waits a little (longer each time) before saying so.
func goOn(done <-chan struct{}, err error, what string, wait *time.Duration) bool {
	if errors.Is(err, net.ErrClosed) {
		return false
	}
	select {
	case <-done:
		return false
	default:
	}
	if errors.Is(err, syscall.ECONNABORTED) || errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	*wait = min(max(2*(*wait), 5*time.Millisecond), time.Second)
	log.Printf("egress: accepting %s: %v; trying again in %s", what, err, *wait)
	select {
	case <-done:
		return false
	case <-time.After(*wait):
		return true
	}
}
