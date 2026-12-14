package egress

import (
	"net"
	"time"
)

// unacked is what the kernel knows of a connection's last words.
type unacked struct {
	// resent is set while something sent to an end that takes it was sent
	// again for want of an answer.
	resent bool
	// heard is how long ago that end last acknowledged anything.
	heard time.Duration
}

// silence measures how long an end has left what it was sent unanswered.
type silence struct{ since time.Time }

// after takes what the kernel says at now and answers for how long nothing was
// heard.
func (s *silence) after(u unacked, now time.Time) time.Duration {
	if !u.resent {
		s.since = time.Time{}
		return 0
	}
	if heard := now.Add(-u.heard); s.since.IsZero() || heard.After(s.since) {
		// Counted from when it was first found, not from the last word: a
		// connection may have been quiet for hours before it was used again.
		s.since = now
	}
	return now.Sub(s.since)
}

// hangUpOnSilence ends a connection whose other end has left what it was sent
// unacknowledged for d, looking every so often: its path went away (a network
// that changed, a NAT that forgot it), and the kernel alone sends again for a
// quarter of an hour before it says so. An end that is there and does not read
// (a server at work on the first half of an upload, a paused download) is left
// alone, however long that takes; the kernel's own setting for this,
// TCP_USER_TIMEOUT, ends that one too.
//
// The connection is shut, not closed: whoever reads it finds its end, as if
// the other side had hung up.
func hangUpOnSilence(c *net.TCPConn, every, d time.Duration) {
	raw, err := c.SyscallConn()
	if err != nil {
		return
	}
	var s silence
	var look func()
	look = func() {
		u, ok := lastWords(raw)
		if !ok {
			return // closed
		}
		if s.after(u, time.Now()) >= d {
			_ = c.CloseRead()
			_ = c.CloseWrite()
			return
		}
		time.AfterFunc(every, look)
	}
	time.AfterFunc(every, look)
}
