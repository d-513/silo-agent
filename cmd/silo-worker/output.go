package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	v1 "silo.agent/gen/silo/v1"
)

// What a shell command or a Python cell prints reaches two readers. The human
// watches it stream into the thread as it is written (outFilter, batched),
// with progress lifted out of it; the model reads it once, when the command
// ends (shapeResult): the text a terminal would be left showing, and a digest
// with the full output saved to a log when it is long.

// progressMarker opens a line a command prints to say how far it has come:
// "::silo-progress 42/100 Encoding", "::silo-progress 42% Encoding" or
// "::silo-progress 7 files". The line is taken out of the output.
const progressMarker = "::silo-progress"

const (
	// resultBudget is how much output the model reads as it is; past it the
	// result is a digest (the control plane still caps at 12000 bytes).
	resultBudget = 10000
	// digestLineMax cuts one very long line in a digest.
	digestLineMax = 400
	// outputDir keeps the full output of a digested result.
	outputDir = "bot/output"
	// outputKeep is how many such logs are kept.
	outputKeep = 30
	// chunkEvery and chunkMax batch the streamed output.
	chunkEvery = 100 * time.Millisecond
	chunkMax   = 8 << 10
	// progressEvery limits how often progress is reported.
	progressEvery = 250 * time.Millisecond
)

// parseMarker reads a progress line, or reports that it is not one.
func parseMarker(line string) (*v1.Progress, bool) {
	line = strings.TrimRight(line, "\r\n")
	rest, ok := strings.CutPrefix(strings.TrimLeft(line, " \t"), progressMarker)
	if !ok || (rest != "" && rest[0] != ' ' && rest[0] != '\t') {
		return nil, false
	}
	rest = strings.TrimSpace(rest)
	head, label, _ := strings.Cut(rest, " ")
	p := &v1.Progress{Label: strings.TrimSpace(label)}
	switch {
	case strings.HasSuffix(head, "%"):
		n, err := strconv.ParseFloat(strings.TrimSuffix(head, "%"), 64)
		if err != nil {
			return &v1.Progress{Label: rest}, true
		}
		p.Done, p.Total = n, 100
	case strings.Contains(head, "/"):
		a, b, _ := strings.Cut(head, "/")
		n, err1 := strconv.ParseFloat(a, 64)
		t, err2 := strconv.ParseFloat(b, 64)
		if err1 != nil || err2 != nil {
			return &v1.Progress{Label: rest}, true
		}
		p.Done, p.Total = n, t
	default:
		n, err := strconv.ParseFloat(head, 64)
		if err != nil {
			return &v1.Progress{Label: rest}, true
		}
		p.Done = n
	}
	return p, true
}

var (
	pctRe      = regexp.MustCompile(`(\d{1,3}(?:\.\d+)?)%`)
	fracRe     = regexp.MustCompile(`(?:^|[\s|\[(])(\d+(?:\.\d+)?)/(\d+(?:\.\d+)?)(?:[\s\]|)]|$)`)
	durationRe = regexp.MustCompile(`Duration: (\d+):(\d\d):(\d\d(?:\.\d+)?)`)
	timeRe     = regexp.MustCompile(`time=(\d+):(\d\d):(\d\d(?:\.\d+)?)`)
)

func hms(m []string) float64 {
	h, _ := strconv.ParseFloat(m[1], 64)
	mi, _ := strconv.ParseFloat(m[2], 64)
	s, _ := strconv.ParseFloat(m[3], 64)
	return h*3600 + mi*60 + s
}

// barDetector reads progress out of output written for a terminal: a bar a
// program redraws with \r (tqdm, curl, wget, pip) or ffmpeg's time= stats
// against the Duration it printed first.
type barDetector struct {
	duration float64
}

// see reads one redrawn segment (the text after a \r, or a line) and answers
// the progress it shows, if any.
func (d *barDetector) see(seg string, redrawn bool) *v1.Progress {
	if m := durationRe.FindStringSubmatch(seg); m != nil {
		d.duration = hms(m)
	}
	if d.duration > 0 {
		if m := timeRe.FindStringSubmatch(seg); m != nil {
			return &v1.Progress{Done: min(hms(m), d.duration), Total: d.duration}
		}
	}
	// Only a redrawn line is a bar: a log line that mentions 40% is not.
	if !redrawn {
		return nil
	}
	ms := pctRe.FindAllStringSubmatch(seg, -1)
	if len(ms) == 0 {
		return nil
	}
	pct, err := strconv.ParseFloat(ms[len(ms)-1][1], 64)
	if err != nil || pct > 100 {
		return nil
	}
	// tqdm also prints n/total: the counts read better than a percentage.
	if f := fracRe.FindStringSubmatch(seg); f != nil {
		n, _ := strconv.ParseFloat(f[1], 64)
		t, _ := strconv.ParseFloat(f[2], 64)
		if t > 0 && n <= t && abs(n/t*100-pct) < 1.5 {
			return &v1.Progress{Done: n, Total: t}
		}
	}
	return &v1.Progress{Done: pct, Total: 100}
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

// outFilter is the streamed side: it takes marker lines out, reads progress,
// and sends the output in batches so a loop printing a line at a time is not
// an event a line.
type outFilter struct {
	send     func(string)
	progress func(*v1.Progress)

	mu       sync.Mutex
	pending  strings.Builder
	held     string // the start of a line that may be a marker
	atStart  bool
	timer    *time.Timer
	det      barDetector
	last     *v1.Progress
	lastSent time.Time
	dirty    bool
	closed   bool
}

func newOutFilter(send func(string), progress func(*v1.Progress)) *outFilter {
	return &outFilter{send: send, progress: progress, atStart: true}
}

// Write takes what the command printed, as it came.
func (f *outFilter) Write(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	s = f.held + s
	f.held = ""
	for s != "" {
		nl := strings.IndexByte(s, '\n')
		if nl < 0 {
			// A line still being written: hold it while it may turn out to
			// be a marker, else show it now (a prompt, a redrawn bar).
			if f.atStart && mayBeMarker(s) {
				f.held = s
				return
			}
			f.see(s)
			f.pending.WriteString(s)
			f.atStart = false
			break
		}
		line := s[:nl+1]
		s = s[nl+1:]
		if f.atStart {
			if p, ok := parseMarker(line); ok {
				f.set(p)
				continue
			}
		}
		f.see(line)
		f.pending.WriteString(line)
		f.atStart = true
	}
	f.schedule()
}

func mayBeMarker(s string) bool {
	t := strings.TrimLeft(s, " \t")
	return strings.HasPrefix(progressMarker, t) || strings.HasPrefix(t, progressMarker)
}

// see looks for a bar in a piece of a line: its redrawn segments are what
// the terminal showed.
func (f *outFilter) see(piece string) {
	piece = strings.TrimRight(piece, "\n")
	segs := strings.Split(piece, "\r")
	redrawn := len(segs) > 1
	for i := len(segs) - 1; i >= 0; i-- {
		if strings.TrimSpace(segs[i]) == "" {
			continue
		}
		if p := f.det.see(segs[i], redrawn); p != nil {
			f.set(p)
		}
		break
	}
}

func (f *outFilter) set(p *v1.Progress) {
	f.last, f.dirty = p, true
}

func (f *outFilter) schedule() {
	if f.pending.Len() >= chunkMax {
		f.flushLocked()
		return
	}
	if f.timer == nil && (f.pending.Len() > 0 || f.dirty) {
		f.timer = time.AfterFunc(chunkEvery, func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.timer = nil
			if !f.closed {
				f.flushLocked()
			}
		})
	}
}

func (f *outFilter) flushLocked() {
	if f.pending.Len() > 0 {
		f.send(f.pending.String())
		f.pending.Reset()
	}
	if f.dirty && f.progress != nil && time.Since(f.lastSent) >= progressEvery {
		f.progress(f.last)
		f.dirty, f.lastSent = false, time.Now()
	}
	if f.dirty && f.timer == nil {
		f.timer = time.AfterFunc(progressEvery, func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.timer = nil
			if !f.closed {
				f.flushLocked()
			}
		})
	}
}

// Close sends what is left. Nothing is sent after it.
func (f *outFilter) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	if f.held != "" {
		if p, ok := parseMarker(f.held); ok {
			f.set(p)
		} else {
			f.pending.WriteString(f.held)
		}
		f.held = ""
	}
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	if f.pending.Len() > 0 {
		f.send(f.pending.String())
		f.pending.Reset()
	}
	if f.dirty && f.progress != nil {
		f.progress(f.last)
		f.dirty = false
	}
	f.closed = true
}

// cleanOutput is the output as a terminal would be left showing it: CRLF is
// a line end, a line redrawn with \r keeps what was drawn last, and progress
// marker lines are gone, and so are the sequences that only tell a terminal
// something and draw nothing (OSC: a window title, which a login shell's
// profile may set as it leaves).
func cleanOutput(s string) string {
	s = dropOSC(s)
	if !strings.ContainsAny(s, "\r") && !strings.Contains(s, progressMarker) {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.SplitAfter(s, "\n")
	var b strings.Builder
	b.Grow(len(s))
	for _, line := range lines {
		if line == "" {
			continue
		}
		if _, ok := parseMarker(line); ok {
			continue
		}
		if strings.Contains(line, "\r") {
			end := ""
			if strings.HasSuffix(line, "\n") {
				line, end = line[:len(line)-1], "\n"
			}
			segs := strings.Split(line, "\r")
			kept := ""
			for i := len(segs) - 1; i >= 0; i-- {
				if segs[i] != "" {
					kept = segs[i]
					break
				}
			}
			line = kept + end
		}
		b.WriteString(line)
	}
	return b.String()
}

// dropOSC takes out operating system commands: ESC ] up to BEL or ESC \.
// One that never ends is left as it is.
func dropOSC(s string) string {
	const start = "\x1b]"
	if !strings.Contains(s, start) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for {
		i := strings.Index(s, start)
		if i < 0 {
			break
		}
		rest := s[i+len(start):]
		end, n := strings.IndexByte(rest, '\a'), 1
		if st := strings.Index(rest, "\x1b\\"); st >= 0 && (end < 0 || st < end) {
			end, n = st, 2
		}
		if end < 0 {
			break
		}
		b.WriteString(s[:i])
		s = rest[end+n:]
	}
	b.WriteString(s)
	return b.String()
}

// shapeResult is what the model reads of a command's output: as it is while
// it fits, else a digest that names the saved log.
func (w *worker) shapeResult(out string) string {
	clean := cleanOutput(out)
	if len(clean) <= resultBudget {
		return clean
	}
	clean = w.mask.Apply(clean)
	path, err := w.saveOutput(clean)
	return digest(clean, path, err, 0, resultBudget)
}

// saveOutput keeps a long output under bot/output, named by its content, so
// printing the same log again does not pile up copies.
func (w *worker) saveOutput(s string) (string, error) {
	sum := sha256.Sum256([]byte(s))
	rel := filepath.Join(outputDir, hex.EncodeToString(sum[:6])+".log")
	full, err := w.resolve(rel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	if _, err := os.Stat(full); err == nil {
		now := time.Now()
		_ = os.Chtimes(full, now, now)
	} else if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
		return "", err
	}
	pruneLogs(filepath.Dir(full), outputKeep)
	return rel, nil
}

// pruneLogs keeps the newest keep .log files of dir.
func pruneLogs(dir string, keep int) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type f struct {
		name string
		mod  time.Time
	}
	var fs []f
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		if info, err := e.Info(); err == nil {
			fs = append(fs, f{e.Name(), info.ModTime()})
		}
	}
	if len(fs) <= keep {
		return
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].mod.After(fs[j].mod) })
	for _, x := range fs[keep:] {
		_ = os.Remove(filepath.Join(dir, x.name))
	}
}

var (
	errorRe = regexp.MustCompile(`(?i)\b(error|errors|failed|failure|fatal|exception|traceback|panic|segmentation fault|denied|cannot|can't|not found|undefined)\b|^E\s|FAIL`)
	warnRe  = regexp.MustCompile(`(?i)\b(warning|warn|deprecated)\b`)
)

// digest stands in for an output too long to read whole: the start, the end,
// the lines around errors and warnings between them, runs of one line folded,
// and a first line that says what was done and where the rest is. base is
// how many lines of the log come before text (for a job read part by part),
// so the line numbers it names are the log's own, as read takes them.
func digest(text, logPath string, logErr error, base, budget int) string {
	text = strings.TrimRight(text, "\n")
	lines := strings.Split(text, "\n")
	n := len(lines)
	where := "Full output: " + logPath + " — page it with the read tool (offset, limit) or search it with grep. Printing it here again is digested the same way."
	if logPath == "" {
		where = "The full output could not be saved"
		if logErr != nil {
			where += " (" + logErr.Error() + ")"
		}
		where += "."
	}
	for _, sz := range [][3]int{{40, 150, 12}, {30, 100, 8}, {20, 60, 6}, {12, 40, 4}, {8, 25, 2}, {5, 15, 0}} {
		head, tail, notes := sz[0], sz[1], sz[2]
		if head+tail >= n {
			head, tail = n, 0
		}
		show := make([]bool, n)
		for i := 0; i < head && i < n; i++ {
			show[i] = true
		}
		for i := max(n-tail, head); i < n; i++ {
			show[i] = true
		}
		between := 0
		for _, re := range []*regexp.Regexp{errorRe, warnRe} {
			for i := head; i < n-tail && between < notes; i++ {
				if show[i] || !re.MatchString(lines[i]) {
					continue
				}
				after := 2
				if strings.HasPrefix(lines[i], "Traceback") {
					after = 14
				}
				for j := max(i-2, head); j <= min(i+after, n-tail-1); j++ {
					show[j] = true
				}
				between++
			}
		}
		body := renderShown(lines, show, base)
		shownBetween := 0
		for i := head; i < n-tail; i++ {
			if show[i] {
				shownBetween++
			}
		}
		parts := []string{fmt.Sprintf("the first %d lines", head)}
		if tail > 0 {
			parts = append(parts, fmt.Sprintf("the last %d", tail))
		}
		if shownBetween > 0 {
			parts = append(parts, fmt.Sprintf("%d lines around errors and warnings between", shownBetween))
		}
		header := fmt.Sprintf("[Output: %s lines, %s. Shown: %s; repeated lines are folded. %s]\n",
			thousands(n), sizeWord(len(text)), joinAnd(parts), where)
		if base > 0 {
			header = fmt.Sprintf("[New output: lines %s–%s of the log, %s. Shown: %s; repeated lines are folded. %s]\n",
				thousands(base+1), thousands(base+n), sizeWord(len(text)), joinAnd(parts), where)
		}
		if out := header + body; len(out) <= budget {
			return out
		}
	}
	// Even the smallest digest is too long (very long lines): the header and
	// the last lines, cut.
	header := fmt.Sprintf("[Output: %s lines, %s; too wide to show. %s]\n", thousands(n), sizeWord(len(text)), where)
	tail := text[max(0, len(text)-(budget-len(header)-100)):]
	if i := strings.IndexByte(tail, '\n'); i >= 0 && i < len(tail)-1 {
		tail = tail[i+1:]
	}
	return header + "[… the end of it:]\n" + validUTF8(tail)
}

// renderShown writes the lines marked to show, a note for each gap and a
// fold for a run of one repeated line.
func renderShown(lines []string, show []bool, base int) string {
	var b strings.Builder
	for i := 0; i < len(lines); {
		if !show[i] {
			j := i
			for j < len(lines) && !show[j] {
				j++
			}
			if j-i == 1 {
				fmt.Fprintf(&b, "[… line %s not shown …]\n", thousands(base+i+1))
			} else {
				fmt.Fprintf(&b, "[… lines %s–%s not shown …]\n", thousands(base+i+1), thousands(base+j))
			}
			i = j
			continue
		}
		j := i + 1
		for j < len(lines) && show[j] && lines[j] == lines[i] {
			j++
		}
		b.WriteString(cutLine(lines[i]) + "\n")
		switch {
		case j-i == 2:
			b.WriteString(cutLine(lines[i]) + "\n")
		case j-i > 2:
			fmt.Fprintf(&b, "[… the line above repeats %s more times …]\n", thousands(j-i-1))
		}
		i = j
	}
	return b.String()
}

func cutLine(s string) string {
	if utf8.RuneCountInString(s) <= digestLineMax {
		return s
	}
	r := []rune(s)
	return string(r[:digestLineMax]) + fmt.Sprintf(" …[+%s characters]", thousands(len(r)-digestLineMax))
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	if n < 0 {
		return s
	}
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func sizeWord(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

func joinAnd(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}
