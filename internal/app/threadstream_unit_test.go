package app

import (
	"strings"
	"testing"

	v1 "silo.agent/gen/silo/v1"
)

func rev(id, run, kind, body string) *v1.RunEvent {
	return &v1.RunEvent{Id: id, RunId: run, Kind: kind, Body: body}
}

func kindsOf(evs []*v1.RunEvent) string {
	var ks []string
	for _, e := range evs {
		ks = append(ks, e.GetKind()+":"+e.GetBody())
	}
	return strings.Join(ks, " ")
}

// A command's output joins across the progress it reports, keeps only the
// newest progress, and is dropped once a result that is not a digest stands
// in its place; a digest's stays, and so does a running command's.
func TestJoinEvents(t *testing.T) {
	got := kindsOf(joinEvents([]*v1.RunEvent{
		rev("1", "r", "tool", "a"),
		rev("2", "r", "tool_chunk", "x"),
		rev("3", "r", toolProgressKind, "p1"),
		rev("4", "r", "tool_chunk", "y"),
		rev("5", "r", toolProgressKind, "p2"),
		rev("6", "r", "tool_result", "plain"),
		rev("7", "r", "tool", "b"),
		rev("8", "r", "tool_chunk", "long"),
		rev("9", "r", "tool_result", "[Output: digest]"),
		rev("10", "r", "chunk", "he"),
		rev("11", "r", "chunk", "llo"),
		rev("12", "r", "tool", "c"),
		rev("13", "r", "tool_chunk", "still"),
	}))
	want := "tool:a progress_placeholder tool_result:plain tool:b tool_chunk:long tool_result:[Output: digest] chunk:hello tool:c tool_chunk:still"
	want = strings.Replace(want, "progress_placeholder", toolProgressKind+":p2", 1)
	if got != want {
		t.Fatalf("joined\n got %s\nwant %s", got, want)
	}
}

// What a slow viewer has not been sent yet is joined, and the event the bus
// hands every viewer is never written to.
func TestLiveQueueJoinsWithoutTouchingTheBus(t *testing.T) {
	q := newLiveQueue()
	a, b := rev("1", "r", "chunk", "he"), rev("2", "r", "chunk", "llo")
	q.put(a)
	q.put(b)
	evs, over, _ := q.take()
	if over || len(evs) != 1 || evs[0].GetBody() != "hello" || evs[0].GetId() != "2" {
		t.Fatalf("queue gave %s", kindsOf(evs))
	}
	if a.GetBody() != "he" || a.GetId() != "1" {
		t.Fatalf("the bus's event was changed: %v", a)
	}
}
