package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/masker"
)

func TestParseMarker(t *testing.T) {
	for _, c := range []struct {
		line        string
		done, total float64
		label       string
		ok          bool
	}{
		{"::silo-progress 42/100 Encoding files\n", 42, 100, "Encoding files", true},
		{"::silo-progress 37.5%", 37.5, 100, "", true},
		{"  ::silo-progress 7 rows", 7, 0, "rows", true},
		{"::silo-progress almost there", 0, 0, "almost there", true},
		{"::silo-progressive", 0, 0, "", false},
		{"echo ::silo-progress 1/2", 0, 0, "", false},
	} {
		p, ok := parseMarker(c.line)
		if ok != c.ok {
			t.Fatalf("%q: ok %v", c.line, ok)
		}
		if ok && (p.GetDone() != c.done || p.GetTotal() != c.total || p.GetLabel() != c.label) {
			t.Fatalf("%q: got %v", c.line, p)
		}
	}
}

func TestBarDetector(t *testing.T) {
	var d barDetector
	if p := d.see(" 42%|████      | 42/100 [00:01<00:02, 30.1it/s]", true); p.GetDone() != 42 || p.GetTotal() != 100 {
		t.Fatalf("tqdm: %v", p)
	}
	if p := d.see(" 37%|███▋      | 370/1000 [00:01<00:02]", true); p.GetDone() != 370 || p.GetTotal() != 1000 {
		t.Fatalf("tqdm counts: %v", p)
	}
	if p := d.see("######                    31.4%", true); p.GetDone() != 31.4 {
		t.Fatalf("curl: %v", p)
	}
	// A log line that names a percentage is not a bar.
	if p := d.see("coverage: 81% of statements", false); p != nil {
		t.Fatalf("log line read as progress: %v", p)
	}
	d.see("  Duration: 00:01:40.00, start: 0.000000, bitrate: 128 kb/s", false)
	if p := d.see("frame=  250 fps= 50 q=-1.0 size=    1024kB time=00:00:25.00 bitrate= 335.5kbits/s", true); p.GetDone() != 25 || p.GetTotal() != 100 {
		t.Fatalf("ffmpeg: %v", p)
	}
}

func TestCleanOutput(t *testing.T) {
	in := "start\r\n 10%|#\r 50%|#####\r100%|##########\nmid\n::silo-progress 3/4 x\nend"
	want := "start\n100%|##########\nmid\nend"
	if got := cleanOutput(in); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	plain := "a\nb\n"
	if got := cleanOutput(plain); got != plain {
		t.Fatalf("plain output changed: %q", got)
	}
	// A window title draws nothing; one that never ends is left alone.
	if got := cleanOutput("a\x1b]0;me@host\ab\x1b]2;t\x1b\\c\n\x1b]0;\a"); got != "abc\n" {
		t.Fatalf("title sequences kept: %q", got)
	}
	if open := "a\x1b]0;never ends"; cleanOutput(open) != open {
		t.Fatalf("an unfinished sequence changed: %q", cleanOutput(open))
	}
}

// An output under the budget is the model's as it is; one over it is a
// digest that says what it is and names the saved log.
func TestShapeResultDigestsLongOutput(t *testing.T) {
	w := &worker{workspace: t.TempDir(), mask: masker.New()}
	short := "hello\nworld\n"
	if got := w.shapeResult(short); got != short {
		t.Fatalf("short output changed: %q", got)
	}
	var b strings.Builder
	for i := 1; i <= 3000; i++ {
		switch i {
		case 1500:
			b.WriteString("src/x.go:12: error: undefined: thing\n")
		default:
			fmt.Fprintf(&b, "compiling module %d of 3000\n", i)
		}
		if i == 2000 {
			for k := 0; k < 200; k++ {
				b.WriteString("retrying...\n")
			}
		}
	}
	b.WriteString("BUILD FAILED\n")
	got := w.shapeResult(b.String())
	if len(got) > resultBudget {
		t.Fatalf("digest is %d bytes", len(got))
	}
	first := strings.SplitN(got, "\n", 2)[0]
	if !strings.HasPrefix(first, "[Output: 3,201 lines") || !strings.Contains(first, "bot/output/") || !strings.Contains(first, "read tool") {
		t.Fatalf("header: %s", first)
	}
	for _, want := range []string{"compiling module 1 of 3000", "error: undefined: thing", "BUILD FAILED", "not shown …]"} {
		if !strings.Contains(got, want) {
			t.Fatalf("digest lacks %q:\n%s", want, got)
		}
	}
	// The log is the whole output, and printing it again finds the same file.
	path := first[strings.Index(first, "bot/output/"):]
	path = path[:strings.Index(path, " ")]
	raw, err := os.ReadFile(filepath.Join(w.workspace, path))
	if err != nil || string(raw) != b.String() {
		t.Fatalf("log: %v (%d bytes)", err, len(raw))
	}
	if again := w.shapeResult(b.String()); again != got {
		t.Fatal("the same output was digested differently")
	}
	ents, _ := os.ReadDir(filepath.Join(w.workspace, outputDir))
	if len(ents) != 1 {
		t.Fatalf("%d logs for one output", len(ents))
	}
}

func TestDigestFoldsRepeats(t *testing.T) {
	var b strings.Builder
	b.WriteString("head\n")
	for i := 0; i < 5000; i++ {
		b.WriteString("same\n")
	}
	got := digest(b.String(), "bot/output/x.log", nil, 0, resultBudget)
	if !strings.Contains(got, "the line above repeats") {
		t.Fatalf("no fold:\n%s", got)
	}
}

func TestDigestOfVeryWideLinesFits(t *testing.T) {
	line := strings.Repeat("x", 50000)
	got := digest(line+"\n"+line+"\n", "bot/output/x.log", nil, 0, resultBudget)
	if len(got) > resultBudget || !strings.HasPrefix(got, "[Output:") {
		t.Fatalf("%d bytes: %.200s", len(got), got)
	}
}

// The stream is batched, marker lines leave it, and progress comes out.
func TestOutFilter(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	var prog []*v1.Progress
	f := newOutFilter(func(s string) {
		mu.Lock()
		sent = append(sent, s)
		mu.Unlock()
	}, func(p *v1.Progress) {
		mu.Lock()
		prog = append(prog, p)
		mu.Unlock()
	})
	for i := 0; i < 50; i++ {
		f.Write(fmt.Sprintf("line %d\n", i))
	}
	f.Write("::silo-prog")
	f.Write("ress 5/10 half\nafter\n")
	f.Write("\r 80%|########  ")
	f.Close()
	mu.Lock()
	defer mu.Unlock()
	all := strings.Join(sent, "")
	if strings.Contains(all, "silo-progress") {
		t.Fatalf("marker streamed: %q", all)
	}
	if !strings.Contains(all, "line 49\nafter\n") {
		t.Fatalf("output: %q", all)
	}
	if len(sent) > 3 {
		t.Fatalf("not batched: %d sends", len(sent))
	}
	if len(prog) == 0 || prog[len(prog)-1].GetDone() != 80 {
		t.Fatalf("progress: %v", prog)
	}
	f.Write("late\n")
	if strings.Contains(strings.Join(sent, ""), "late") {
		t.Fatal("sent after Close")
	}
}

func shellWorker(t *testing.T) *worker {
	t.Helper()
	if bashPath() == "/bin/sh" {
		t.Skip("bash is not installed")
	}
	return &worker{workspace: t.TempDir(), mask: masker.New()}
}

// The terminal is bash, and the conversation's directory carries to its next
// command; nothing else does.
func TestShellIsBashAndKeepsTheDirectory(t *testing.T) {
	w := shellWorker(t)
	ctx := context.Background()
	out, err := w.shell(ctx, "r", "chat1", `[[ 1 == 1 ]] && arr=(a b) && echo "${#arr[@]}" && mkdir -p sub && cd sub && export KEEP=1`, nil)
	if err != nil || strings.TrimSpace(out) != "2" {
		t.Fatalf("bash: %v %q", err, out)
	}
	out, _ = w.shell(ctx, "r", "chat1", `pwd; echo "keep=${KEEP:-}"`, nil)
	if !strings.Contains(out, "/sub\n") || !strings.Contains(out, "keep=\n") {
		t.Fatalf("second command: %q", out)
	}
	out, _ = w.shell(ctx, "r", "chat2", `pwd`, nil)
	if strings.Contains(out, "/sub") {
		t.Fatalf("another conversation moved too: %q", out)
	}
	// A line number in an error is the command's own.
	// (Compared with the same bash run bare: macOS's bash 3.2 counts from 0.)
	bare, _ := exec.Command(bashPath(), "-lc", "true\nfalse_cmd_xyz").CombinedOutput()
	out, _ = w.shell(ctx, "r", "chat3", "true\nfalse_cmd_xyz", nil)
	if want := strings.SplitN(string(bare), ":", 3)[1]; !strings.Contains(out, want+":") {
		t.Fatalf("line numbers moved: %q, bare bash says %q", out, bare)
	}
}

// A process left in the background does not hold the call open.
func TestShellDoesNotWaitForBackgroundProcess(t *testing.T) {
	w := shellWorker(t)
	start := time.Now()
	out, err := w.shell(context.Background(), "r", "", `sleep 30 & echo started`, nil)
	if err != nil || time.Since(start) > 5*time.Second {
		t.Fatalf("took %v: %v", time.Since(start), err)
	}
	if !strings.Contains(out, "started") || !strings.Contains(out, "background: true") {
		t.Fatalf("output: %q", out)
	}
}

// A timeout ends the command's whole process group.
func TestShellTimeoutKillsTheGroup(t *testing.T) {
	w := shellWorker(t)
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	out, _ := w.shell(ctx, "r", "", `(sleep 1; touch `+dir+`/child-lived) & sleep 30`, nil)
	if time.Since(start) > 5*time.Second {
		t.Fatalf("took %v", time.Since(start))
	}
	if !strings.Contains(out, "error:") {
		t.Fatalf("output: %q", out)
	}
	time.Sleep(1500 * time.Millisecond)
	if _, err := os.Stat(dir + "/child-lived"); err == nil {
		t.Fatal("a child outlived the timeout")
	}
}

func TestBackgroundJob(t *testing.T) {
	w := shellWorker(t)
	ctx := context.Background()
	if _, err := w.shell(ctx, "r", "chat1", "mkdir -p here && cd here", nil); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	raw, err := w.startJob(ctx, "run1", &v1.JobStartCmd{JobId: "j1", Name: "count", Session: "chat1",
		Command: `pwd; for i in 1 2 3; do echo "::silo-progress $i/3 step"; echo "line $i"; sleep 0.3; done; exit 3`})
	if err != nil {
		t.Fatal(err)
	}
	var first map[string]any
	_ = json.Unmarshal([]byte(raw), &first)
	if first["log"] != "bot/jobs/j1.log" || !strings.Contains(fmt.Sprint(first["output"]), "/here") {
		t.Fatalf("start: %s", raw)
	}
	if strings.Contains(fmt.Sprint(first["output"]), "silo-progress") {
		t.Fatalf("marker in output: %s", raw)
	}
	if time.Since(start) > 4*time.Second {
		t.Fatal("start waited for the job")
	}
	j := w.jobs.get("j1")
	select {
	case <-j.done:
	case <-time.After(10 * time.Second):
		t.Fatal("job did not end")
	}
	raw, _ = w.watchJob(&v1.JobWatchCmd{JobId: "j1", Mode: "new"})
	var look map[string]any
	_ = json.Unmarshal([]byte(raw), &look)
	if look["state"] != "exited" || look["exit_code"] != float64(3) || !strings.Contains(fmt.Sprint(look["output"]), "line 3") {
		t.Fatalf("watch: %s", raw)
	}
	if p, _ := look["progress"].(map[string]any); p["done"] != float64(3) || p["total"] != float64(3) {
		t.Fatalf("progress: %s", raw)
	}
	raw, _ = w.watchJob(&v1.JobWatchCmd{JobId: "j1", Mode: "new"})
	if !strings.Contains(raw, "Nothing new") {
		t.Fatalf("second look: %s", raw)
	}
	raw, _ = w.watchJob(&v1.JobWatchCmd{JobId: "j1", Mode: "tail"})
	if !strings.Contains(raw, "line 1") {
		t.Fatalf("tail: %s", raw)
	}
	snap := w.jobs.snapshot(w)
	if len(snap.GetJobs()) != 1 || snap.GetJobs()[0].GetState() != "exited" || snap.GetJobs()[0].GetLastLine() != "line 3" {
		t.Fatalf("snapshot: %v", snap)
	}
}

func TestStopJob(t *testing.T) {
	w := shellWorker(t)
	if _, err := w.startJob(context.Background(), "", &v1.JobStartCmd{JobId: "j2", Command: "sleep 60 & sleep 60"}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := w.stopJob("j2"); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("stop took %v", time.Since(start))
	}
	if j := w.jobs.get("j2"); j.state != "stopped" {
		t.Fatalf("state %s", j.state)
	}
}
