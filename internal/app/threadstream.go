package app

import (
	"strings"
	"sync"

	"google.golang.org/protobuf/proto"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/textx"
)

// A reply streams as hundreds of small events (a chunk per token, a line of
// command output at a time), and each is a row of the run's log. A viewer
// needs what they add up to, not each step: what is sent to a viewer is
// joined first (joinEvents), so opening a chat or reconnecting costs one event
// per streamed stretch instead of one per token, and a viewer on a slow link
// is sent the stretch as it stands when it can take it, never cut off
// because it fell behind (liveQueue).

// joinable are the kinds a run of which folds the same as one event holding
// their bodies end to end (the thread appends each to the same block). A
// progress or usage event replaces the one before.
var joinable = map[string]bool{
	"chunk": true, "thinking_chunk": true, "tool_chunk": true, "tool_args_chunk": true,
	toolProgressKind: true, "usage": true,
}

// replaces are the joinable kinds whose newest event says it all.
var replaces = map[string]bool{toolProgressKind: true, "usage": true}

// streamTail is how much of a command's streamed output a viewer is sent: the
// thread keeps (and shows) the end of it, and the whole is in the Bot's log.
const streamTail = 128 << 10

// join folds b into a when both are a stretch of the same stream: it answers
// whether it did. The joined event takes b's id, so a reconnect after it
// starts past both.
func join(a, b *v1.RunEvent) bool {
	if a.GetKind() != b.GetKind() || !joinable[b.GetKind()] || a.GetRunId() != b.GetRunId() || a.GetChatId() != b.GetChatId() {
		return false
	}
	if b.GetKind() == "tool_args_chunk" && a.GetTool() != b.GetTool() {
		return false
	}
	body := b.GetBody()
	if !replaces[b.GetKind()] {
		body = a.GetBody() + body
		if b.GetKind() == "tool_chunk" && len(body) > streamTail {
			body = textx.ValidUTF8(body[len(body)-streamTail:])
		}
	}
	a.Id, a.Body, a.Tool, a.CreatedAt = b.GetId(), body, b.GetTool(), b.GetCreatedAt()
	return true
}

// appendJoined adds ev to out, joined into the stretch it continues. A
// command's progress between two pieces of its output is passed over: the
// thread puts both on the same row, whatever their order.
func appendJoined(out []*v1.RunEvent, ev *v1.RunEvent) []*v1.RunEvent {
	n := len(out)
	if n > 0 && join(out[n-1], ev) {
		return out
	}
	if ev.GetKind() == "tool_chunk" && n > 1 && out[n-1].GetKind() == toolProgressKind && out[n-1].GetRunId() == ev.GetRunId() && join(out[n-2], ev) {
		return out
	}
	return append(out, ev)
}

// joinEvents is a replay as a viewer is sent it: every stretch joined, and the
// output a finished command streamed dropped when the thread would not show
// it (only a digest's row shows what streamed beside the digest the Bot read).
func joinEvents(evs []*v1.RunEvent) []*v1.RunEvent {
	out := make([]*v1.RunEvent, 0, len(evs))
	for _, ev := range evs {
		out = appendJoined(out, ev)
	}
	keep := out[:0]
	for i, ev := range out {
		if ev.GetKind() == "tool_chunk" && !streamShown(out[i+1:], ev.GetRunId()) {
			continue
		}
		keep = append(keep, ev)
	}
	return keep
}

// streamShown says whether the output streamed before rest is still drawn: the
// command is running or was cut off (no result yet), or its result is a
// digest of it.
func streamShown(rest []*v1.RunEvent, runID string) bool {
	for _, ev := range rest {
		if ev.GetRunId() != runID {
			continue
		}
		switch ev.GetKind() {
		case "tool_result":
			return strings.HasPrefix(ev.GetBody(), "[Output:")
		case "done":
			return true
		}
	}
	return true
}

// liveQueueMax is how many events a viewer may fall behind by, joined
// stretches counting one, before its stream is ended (it reconnects and is
// sent the rest from the log).
const liveQueueMax = 4096

// liveQueue takes a viewer's live events as fast as the bus hands them over
// and gives them to the sender joined, so a viewer that cannot keep up gets
// fewer, longer events instead of a subscription that overflows.
type liveQueue struct {
	mu     sync.Mutex
	evs    []*v1.RunEvent
	over   bool
	closed bool
	ready  chan struct{}
}

func newLiveQueue() *liveQueue { return &liveQueue{ready: make(chan struct{}, 1)} }

func (q *liveQueue) put(ev *v1.RunEvent) {
	q.mu.Lock()
	// A queued event is the queue's own: joining writes to it.
	q.evs = appendJoined(q.evs, clone(ev))
	if len(q.evs) > liveQueueMax {
		q.over = true
	}
	q.mu.Unlock()
	q.signal()
}

func (q *liveQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.signal()
}

func (q *liveQueue) signal() {
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

// take is everything queued, and whether the queue is over (overflowed or
// closed by the bus).
func (q *liveQueue) take() (evs []*v1.RunEvent, over, closed bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	evs, q.evs = q.evs, nil
	return evs, q.over, q.closed
}

// clone copies the fields join writes, so an event the bus hands every viewer
// is never changed under another.
func clone(ev *v1.RunEvent) *v1.RunEvent {
	if !joinable[ev.GetKind()] {
		return ev
	}
	return proto.Clone(ev).(*v1.RunEvent)
}
