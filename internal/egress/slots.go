package egress

import (
	"context"
	"log"
	"sync"
	"time"
)

const (
	// maxConnsPerClient is how many connections one client may hold through
	// the gateway at once, over every door. A browser keeps at most a few
	// hundred (six to a site, 256 in all, and its tunnels); a box past this
	// is flooding the one gateway every Bot shares.
	maxConnsPerClient = 2048
	// maxWaiting is how many more may wait for one of those to end, each for
	// slotWait. A page opening a crowd of them at once is slowed by it, not
	// broken; what is past both is closed at once.
	maxWaiting = 256
	slotWait   = 10 * time.Second
	// slotNews is how often a client past its share is named in the log.
	slotNews = 30 * time.Second
)

// slots shares the gateway's connections out among its clients.
type slots struct {
	max, waiting int
	wait         time.Duration

	mu sync.Mutex
	by map[string]*clientSlots
}

// clientSlots is one client's connections: how many are open, and who waits for
// one of them to end, first come first served.
type clientSlots struct {
	open    int
	waiting []chan struct{}
	turned  int // away since the log was last told
	told    time.Time
}

func newSlots() *slots {
	return &slots{max: maxConnsPerClient, waiting: maxWaiting, wait: slotWait, by: map[string]*clientSlots{}}
}

// take takes one of c's slots, waiting a while when there is none. full says
// there was no room to wait in either.
func (s *slots) take(ctx context.Context, c *Client) (release func(), full bool) {
	if s == nil {
		return func() {}, false
	}
	k := clientKey(c)
	s.mu.Lock()
	cs := s.by[k]
	if cs == nil {
		cs = &clientSlots{}
		s.by[k] = cs
	}
	if cs.open < s.max {
		cs.open++
		s.mu.Unlock()
		return s.releaser(k, cs), false
	}
	if len(cs.waiting) >= s.waiting {
		s.turnedAway(c, cs)
		s.mu.Unlock()
		return nil, true
	}
	mine := make(chan struct{})
	cs.waiting = append(cs.waiting, mine)
	s.mu.Unlock()

	t := time.NewTimer(s.wait)
	defer t.Stop()
	select {
	case <-mine:
		return s.releaser(k, cs), false
	case <-t.C:
	case <-ctx.Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, w := range cs.waiting {
		if w == mine {
			cs.waiting = append(cs.waiting[:i:i], cs.waiting[i+1:]...)
			s.turnedAway(c, cs)
			return nil, false
		}
	}
	// It came just now.
	return s.releaser(k, cs), false
}

// releaser gives a slot of cs back, once, to who waits longest for it.
func (s *slots) releaser(k string, cs *clientSlots) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if len(cs.waiting) > 0 {
				close(cs.waiting[0])
				cs.waiting = cs.waiting[1:]
				return
			}
			if cs.open--; cs.open == 0 {
				delete(s.by, k)
			}
		})
	}
}

// turnedAway tells the log that one of c's connections got no slot, not once
// for each.
func (s *slots) turnedAway(c *Client, cs *clientSlots) {
	cs.turned++
	if now := time.Now(); now.Sub(cs.told) >= slotNews {
		log.Printf("egress: %s has too many connections open; turned away %d more", clientName(c), cs.turned)
		cs.told, cs.turned = now, 0
	}
}

// open is how many connections c has open.
func (s *slots) open(c *Client) int {
	if s == nil {
		return 1
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cs := s.by[clientKey(c)]; cs != nil {
		return cs.open
	}
	return 0
}
