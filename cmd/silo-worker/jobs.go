package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	v1 "silo.agent/gen/silo/v1"
)

// Background jobs: a bash command the Bot starts and does not wait for. It
// runs in its own session (a terminal call's timeout or Stop does not reach
// it), with no time limit, its output in bot/jobs/<id>.log. The worker tells
// the control plane how each one is doing (JobUpdate, at most once a second
// while it runs, at once when it ends) and everything it knows on each
// connection (JobSnapshot); a job lives only as long as this worker, so one a
// restart lost is simply missing from the snapshot.

const (
	jobsDir      = "bot/jobs"
	jobsMax      = 8               // running at once
	jobsKept     = 50              // ended ones remembered
	jobFirstWait = 2 * time.Second // how long a start waits for first output
	jobStopGrace = 3 * time.Second // SIGTERM to SIGKILL
	jobReport    = time.Second     // updates while running
	jobWatchMax  = 2 << 20         // what one look reads at most
	jobTailMax   = 64 << 10        // what the console's view reads
	jobLookMax   = 6000            // what one look answers before a digest
	jobFirstMax  = 2000            // the start's first output
	jobLineMax   = 300             // the last line, for a glance
)

var jobIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type bgJob struct {
	mu       sync.Mutex
	id       string
	name     string
	command  string
	runID    string
	log      string // workspace-relative
	path     string
	state    string // running | exited | stopped
	exit     int
	started  time.Time
	ended    time.Time
	lastOut  time.Time
	progress *v1.Progress
	lastLine string
	partial  string // the line being written
	det      barDetector
	pgid     int
	stopping bool
	done     chan struct{}
	// mark is how far mode "new" has read (bytes, and the lines before it).
	mark     int64
	markLine int
	// reported is when an update last went out; pending, that one is due.
	reported time.Time
	pending  bool
}

type jobTable struct {
	mu    sync.Mutex
	jobs  map[string]*bgJob
	order []string
}

func (t *jobTable) get(id string) *bgJob {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.jobs[id]
}

func (t *jobTable) running() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := 0
	for _, j := range t.jobs {
		j.mu.Lock()
		if j.state == "running" {
			n++
		}
		j.mu.Unlock()
	}
	return n
}

func (t *jobTable) add(j *bgJob) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.jobs == nil {
		t.jobs = map[string]*bgJob{}
	}
	t.jobs[j.id] = j
	t.order = append(t.order, j.id)
	// Forget the oldest ended jobs past the limit.
	for len(t.order) > jobsKept+jobsMax {
		forgot := false
		for i, id := range t.order {
			o := t.jobs[id]
			o.mu.Lock()
			ended := o.state != "running"
			o.mu.Unlock()
			if ended {
				delete(t.jobs, id)
				t.order = append(t.order[:i], t.order[i+1:]...)
				forgot = true
				break
			}
		}
		if !forgot {
			break
		}
	}
}

func (t *jobTable) snapshot(w *worker) *v1.JobSnapshot {
	t.mu.Lock()
	ids := append([]string(nil), t.order...)
	t.mu.Unlock()
	out := &v1.JobSnapshot{}
	for _, id := range ids {
		if j := t.get(id); j != nil {
			j.mu.Lock()
			out.Jobs = append(out.Jobs, w.jobUpdate(j))
			j.mu.Unlock()
		}
	}
	return out
}

// jobUpdate is a job as the control plane hears of it. Hold j.mu.
func (w *worker) jobUpdate(j *bgJob) *v1.JobUpdate {
	u := &v1.JobUpdate{
		JobId: j.id, Name: j.name, Command: validUTF8(w.mask.Apply(j.command)), RunId: j.runID,
		State: j.state, ExitCode: int32(j.exit), Progress: j.progress,
		LastLine: validUTF8(w.mask.Apply(j.lastLine)), Log: j.log, StartedMs: j.started.UnixMilli(),
	}
	if !j.ended.IsZero() {
		u.EndedMs = j.ended.UnixMilli()
	}
	if !j.lastOut.IsZero() {
		u.LastOutputMs = j.lastOut.UnixMilli()
	}
	return u
}

// report sends a job's state: at once when it changed state, else at most
// once a second (a later report carries what was skipped).
func (w *worker) report(j *bgJob, now bool) {
	j.mu.Lock()
	if !now && time.Since(j.reported) < jobReport {
		if !j.pending {
			j.pending = true
			wait := jobReport - time.Since(j.reported)
			time.AfterFunc(wait, func() {
				j.mu.Lock()
				due := j.pending
				j.mu.Unlock()
				if due {
					w.report(j, true)
				}
			})
		}
		j.mu.Unlock()
		return
	}
	j.pending = false
	j.reported = time.Now()
	u := w.jobUpdate(j)
	j.mu.Unlock()
	w.mu.Lock()
	st := w.stream
	w.mu.Unlock()
	if st != nil {
		_ = w.send(st, &v1.CmdEvent{Body: &v1.CmdEvent_Job{Job: u}})
	}
}

// startJob starts a job and answers once it has run for a moment (or ended),
// with what it printed by then.
func (w *worker) startJob(ctx context.Context, runID string, req *v1.JobStartCmd) (string, error) {
	id := req.GetJobId()
	if !jobIDRe.MatchString(id) {
		return "", errors.New("bad job id")
	}
	if w.jobs.get(id) != nil {
		return "", errors.New("a job with that id exists")
	}
	if w.jobs.running() >= jobsMax {
		return "", fmt.Errorf("%d jobs are already running on this machine; wait for one to end or stop one first", jobsMax)
	}
	rel := filepath.Join(jobsDir, id+".log")
	full, err := w.resolve(rel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	logf, err := os.OpenFile(full, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		name = oneLineOf(req.GetCommand(), 60)
	}
	c := exec.Command(bashPath(), "-lc", req.GetCommand())
	c.Dir = w.cwdOf(req.GetSession())
	c.Env = w.childEnv(runID)
	// Its own session: nothing the terminal or a cell does to its group, and
	// no terminal hangup, reaches it.
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	r, wr, err := os.Pipe()
	if err != nil {
		logf.Close()
		return "", err
	}
	c.Stdout, c.Stderr = wr, wr
	if err := c.Start(); err != nil {
		logf.Close()
		r.Close()
		wr.Close()
		return "", err
	}
	wr.Close()
	j := &bgJob{
		id: id, name: name, command: req.GetCommand(), runID: runID, log: rel, path: full,
		state: "running", started: time.Now(), pgid: c.Process.Pid, done: make(chan struct{}),
	}
	w.jobs.add(j)

	read := make(chan struct{})
	go func() {
		defer close(read)
		defer r.Close()
		defer logf.Close()
		b := make([]byte, 32<<10)
		for {
			n, err := r.Read(b)
			if n > 0 {
				_, _ = logf.Write(b[:n])
				w.jobOutput(j, string(b[:n]))
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		err := c.Wait()
		// What the job printed last may still be in the pipe; a process it
		// left behind may hold the pipe open, so not for long.
		select {
		case <-read:
		case <-time.After(500 * time.Millisecond):
		}
		j.mu.Lock()
		j.ended = time.Now()
		j.exit = 0
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			j.exit = ee.ExitCode()
		}
		j.state = "exited"
		if j.stopping {
			j.state = "stopped"
		}
		j.mu.Unlock()
		close(j.done)
		w.report(j, true)
	}()
	w.report(j, true)

	select {
	case <-j.done:
	case <-time.After(jobFirstWait):
	case <-ctx.Done():
	}
	first, _ := readFrom(full, 0, jobFirstMax+1)
	first = cleanOutput(first)
	if len(first) > jobFirstMax {
		first = first[:jobFirstMax] + "\n…"
	}
	j.mu.Lock()
	ans := map[string]any{"id": id, "name": name, "log": rel, "state": j.state, "output": validUTF8(w.mask.Apply(first))}
	if j.state != "running" {
		ans["exit_code"] = j.exit
	}
	j.mu.Unlock()
	b, _ := json.Marshal(ans)
	return string(b), nil
}

// jobOutput notes what a job printed: when, its newest line, its progress.
func (w *worker) jobOutput(j *bgJob, s string) {
	j.mu.Lock()
	j.lastOut = time.Now()
	text := j.partial + s
	lines := strings.Split(text, "\n")
	j.partial = lines[len(lines)-1]
	if len(j.partial) > 4096 {
		j.partial = j.partial[len(j.partial)-4096:]
	}
	for i, line := range lines {
		last := i == len(lines)-1
		if last && line == "" {
			continue
		}
		if p, ok := parseMarker(line); ok {
			if !last {
				j.progress = p
			}
			continue
		}
		// A line that only tells a terminal something is no line.
		segs := strings.Split(dropOSC(line), "\r")
		seg := ""
		for k := len(segs) - 1; k >= 0; k-- {
			if strings.TrimSpace(segs[k]) != "" {
				seg = segs[k]
				break
			}
		}
		if seg == "" {
			continue
		}
		if p := j.det.see(seg, len(segs) > 1); p != nil {
			j.progress = p
		}
		j.lastLine = oneLineOf(seg, jobLineMax)
	}
	j.mu.Unlock()
	w.report(j, false)
}

// stopJob ends a job: its whole session gets SIGTERM, then SIGKILL.
func (w *worker) stopJob(id string) (string, error) {
	j := w.jobs.get(id)
	if j == nil {
		return "", errors.New("no such job on this machine")
	}
	j.mu.Lock()
	if j.state != "running" {
		st := j.state
		j.mu.Unlock()
		return `{"state":"` + st + `"}`, nil
	}
	j.stopping = true
	pgid := j.pgid
	j.mu.Unlock()
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	select {
	case <-j.done:
	case <-time.After(jobStopGrace):
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		<-j.done
	}
	return `{"state":"stopped"}`, nil
}

// watchJob answers a job's state and output: "new" is what came since the
// last such look (digested when long, its line numbers the log's own),
// "tail" the end of the log without moving that mark.
func (w *worker) watchJob(req *v1.JobWatchCmd) (string, error) {
	j := w.jobs.get(req.GetJobId())
	if j == nil {
		return "", errors.New("no such job on this machine")
	}
	if req.GetMode() == "tail" {
		max := int64(req.GetMaxBytes())
		if max <= 0 || max > jobTailMax {
			max = jobTailMax
		}
		size := fileSize(j.path)
		from := max64(0, size-max)
		text, _ := readFrom(j.path, from, int(max))
		b, _ := json.Marshal(map[string]any{"text": validUTF8(w.mask.Apply(cleanOutput(text))), "truncated": from > 0})
		return string(b), nil
	}
	j.mu.Lock()
	mark, markLine := j.mark, j.markLine
	j.mu.Unlock()
	text, _ := readFrom(j.path, mark, jobWatchMax)
	skipped := 0
	if size := fileSize(j.path); size-mark > jobWatchMax {
		// More came than one look reads: the newest part, the rest named.
		skipped = int(size - mark - jobWatchMax)
		text, _ = readFrom(j.path, size-jobWatchMax, jobWatchMax)
	}
	// A line still being written is left for the next look.
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		text = text[:i+1]
	} else if j.isRunning() {
		text = ""
	}
	lines := strings.Count(text, "\n")
	j.mu.Lock()
	if skipped > 0 {
		j.mark = fileSize(j.path) - int64(len(text))
		j.mark = max64(j.mark, mark)
	} else {
		j.mark = mark + int64(len(text))
	}
	j.markLine = markLine + lines
	ans := map[string]any{
		"id": j.id, "name": j.name, "state": j.state, "log": j.log,
		"running_for": time.Since(j.started).Round(time.Second).String(),
	}
	if j.state != "running" {
		ans["exit_code"] = j.exit
		ans["ran_for"] = j.ended.Sub(j.started).Round(time.Second).String()
		delete(ans, "running_for")
	}
	if p := j.progress; p != nil {
		ans["progress"] = map[string]any{"done": p.GetDone(), "total": p.GetTotal(), "label": p.GetLabel()}
	}
	j.mu.Unlock()
	clean := w.mask.Apply(cleanOutput(text))
	switch {
	case strings.TrimSpace(clean) == "":
		ans["output"] = ""
		ans["note"] = "Nothing new since the last look."
	case len(clean) <= jobLookMax && skipped == 0:
		ans["output"] = clean
	default:
		out := digest(clean, j.log, nil, markLine, jobLookMax)
		if skipped > 0 {
			out = fmt.Sprintf("[%s of older output were skipped; they are in the log.]\n", sizeWord(skipped)) + out
		}
		ans["output"] = out
	}
	b, _ := json.Marshal(ans)
	return validUTF8(string(b)), nil
}

func (j *bgJob) isRunning() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.state == "running"
}

func readFrom(path string, off int64, n int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return "", err
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(n)))
	return string(b), err
}

func fileSize(path string) int64 {
	if info, err := os.Stat(path); err == nil {
		return info.Size()
	}
	return 0
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// oneLineOf is s as one trimmed line of at most n runes.
func oneLineOf(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
