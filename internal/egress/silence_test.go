package egress

import (
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// Silence is counted from when something was first found to go unanswered:
// hours without a word before that are an idle connection, and any word in
// between starts it over.
func TestSilenceIsCountedFromTheFirstUnanswered(t *testing.T) {
	t0 := time.Now()
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	var s silence
	for _, step := range []struct {
		at     int
		resent bool
		heard  int
		want   int
	}{
		{0, false, 7200, 0},
		{5, true, 7205, 0}, // used again after two hours
		{10, true, 7210, 5},
		{15, true, 1, 0}, // it was only slow
		{20, true, 6, 5},
		{40, true, 26, 25},
		{45, false, 1, 0},
		{50, true, 6, 0},
	} {
		u := unacked{resent: step.resent, heard: time.Duration(step.heard) * time.Second}
		if got := s.after(u, at(step.at)); got != time.Duration(step.want)*time.Second {
			t.Errorf("at %ds: silent for %s, want %ds", step.at, got, step.want)
		}
	}
}

// An origin that stops reading is there all the same: one that works on the
// start of an upload for a minute, a stream somebody paused. Its connection
// stays, and what waits for it arrives once it reads again.
func TestAnEndThatOnlyDoesNotReadIsKept(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	o, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	hangUpOnSilence(c.(*net.TCPConn), 10*time.Millisecond, 50*time.Millisecond)
	const size = 32 << 20
	wrote := make(chan error, 1)
	go func() {
		_, err := c.Write(make([]byte, size))
		_ = c.(*net.TCPConn).CloseWrite()
		wrote <- err
	}()
	select {
	case err := <-wrote:
		t.Fatalf("the write did not wait for the reader: %v", err)
	case <-time.After(1500 * time.Millisecond):
	}
	if n, err := io.Copy(io.Discard, o); n != size || err != nil {
		t.Fatalf("%d of %d bytes arrived: %v", n, size, err)
	}
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
}

// One whose path is gone is given up. It takes a network to lose, so this one
// is by hand: SILO_EGRESS_BLACKHOLE is an address that takes connections and,
// once a line is written to it, answers nothing any more.
func TestAnEndThatIsGoneIsGivenUp(t *testing.T) {
	addr := os.Getenv("SILO_EGRESS_BLACKHOLE")
	if addr == "" {
		t.Skip("SILO_EGRESS_BLACKHOLE is not set")
	}
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	hangUpOnSilence(c.(*net.TCPConn), 200*time.Millisecond, 2*time.Second)
	start := time.Now()
	for range 3 {
		if _, err := c.Write([]byte("hello\n")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	_ = c.SetReadDeadline(time.Now().Add(20 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("after %s: %v, want the end", time.Since(start), err)
	}
	t.Logf("given up after %s", time.Since(start))
}
