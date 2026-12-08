package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"silo.agent/internal/desktop"
)

func (w *worker) childEnv(runID string) []string {
	var out []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "SILO_BOT_TOKEN=") || strings.HasPrefix(e, "SILO_CP_URL=") || strings.HasPrefix(e, "SILO_RUN_ID=") || strings.HasPrefix(e, "PYTHONPATH=") ||
			strings.HasPrefix(e, "SHELL=") || strings.HasPrefix(e, "PYTHONUNBUFFERED=") {
			continue
		}
		out = append(out, e)
	}
	sock := os.Getenv("SILO_WORKER_SOCK")
	if sock == "" {
		sock = "/var/run/silo/worker.sock"
	}
	// Bash is the box's shell (/bin/sh stays dash). Python writes as it goes,
	// so a script run from the shell streams instead of printing at its end.
	out = append(out, "SILO_WORKER_SOCK="+sock, "PYTHONPATH=/opt/silo", "SHELL="+bashPath(), "PYTHONUNBUFFERED=1")
	if runID != "" {
		out = append(out, "SILO_RUN_ID="+runID)
	}
	return out
}

// bashPath is the shell commands run in.
func bashPath() string {
	if _, err := os.Stat("/bin/bash"); err == nil {
		return "/bin/bash"
	}
	if p, err := exec.LookPath("bash"); err == nil {
		return p
	}
	return "/bin/sh"
}

// cwdTrap leaves the directory a command ended in where the worker reads it,
// so the conversation's next command starts there. It is the first line of
// the script, joined with ';' so the command's own line numbers stay right.
const cwdTrap = `__silo_cwd=$SILO_CWD_OUT; unset SILO_CWD_OUT; trap 'pwd > "$__silo_cwd" 2>/dev/null' EXIT; `

// cwdOf is where a conversation's next command starts: where its last one
// ended, while that folder still exists.
func (w *worker) cwdOf(session string) string {
	if session != "" {
		w.mu.Lock()
		d := w.cwds[session]
		w.mu.Unlock()
		if d != "" {
			if info, err := os.Stat(d); err == nil && info.IsDir() {
				return d
			}
		}
	}
	return w.workspace
}

func (w *worker) setCwd(session, dir string) {
	if session == "" || dir == "" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cwds == nil {
		w.cwds = map[string]string{}
	}
	w.cwds[session] = dir
}

// shell runs a terminal command in bash, in the directory the conversation's
// last command left. Only the directory carries over: each command is a new
// shell, so variables, functions and options do not.
func (w *worker) shell(ctx context.Context, runID, session, command string, chunk func(string)) (string, error) {
	f, err := os.CreateTemp("", "silo-cwd-*")
	if err != nil {
		return "", err
	}
	cwdFile := f.Name()
	f.Close()
	defer os.Remove(cwdFile)
	out, err := w.runCmd(ctx, runID, chunk, w.cwdOf(session), []string{"SILO_CWD_OUT=" + cwdFile}, bashPath(), "-lc", cwdTrap+command)
	if raw, rerr := os.ReadFile(cwdFile); rerr == nil {
		if d := strings.TrimSpace(string(raw)); d != "" {
			w.setCwd(session, d)
		}
	}
	return out, err
}

// python runs code for exec_python. With a session it runs in that session's
// persistent interpreter (kernel.go); without one, or when no interpreter can
// be had, in a throwaway one.
func (w *worker) python(ctx context.Context, runID, session, code string, chunk func(string)) (string, error) {
	if desktop.WantsChromium(code) {
		if _, err := w.ensureChrome(ctx); err != nil {
			return "", err
		}
	}
	if session != "" {
		// A session named after its run is that run's alone (an automation's
		// firing): nothing comes back to it.
		if k := w.kernels.getFor(w, session, session == runID); k != nil {
			defer w.kernels.release(k)
			return k.run(ctx, &w.kernels, session, runID, code, chunk), nil
		}
	}
	return w.runCmd(ctx, runID, chunk, w.workspace, nil, "python3", "-c", code)
}

// lingerGrace is how long a command's output is still read after it exits,
// for what its last writes left in the pipe.
const lingerGrace = 150 * time.Millisecond

// lingering is said when a process the command started in the background
// still holds its output: its later output is not read.
const lingering = "\n[A process this command started in the background is still running; what it prints from now on is not shown. Start long-running processes with background: true to keep their output in a log.]"

// runCmd runs one command to its end and answers what it printed. Its output
// goes through a pipe of our own, not os/exec's, so a process it leaves in
// the background (`server &`) does not hold the call open; the command runs
// in its own process group, which a timeout or a Stop ends whole.
func (w *worker) runCmd(ctx context.Context, runID string, chunk func(string), dir string, env []string, name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	c.Dir = dir
	c.Env = append(w.childEnv(runID), env...)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	r, wr, err := os.Pipe()
	if err != nil {
		return "", err
	}
	c.Stdout, c.Stderr = wr, wr
	if err := c.Start(); err != nil {
		r.Close()
		wr.Close()
		return "", err
	}
	wr.Close()

	var mu sync.Mutex
	var buf bytes.Buffer
	collecting := true
	read := make(chan struct{})
	go func() {
		defer close(read)
		defer r.Close()
		b := make([]byte, 32<<10)
		for {
			n, err := r.Read(b)
			if n > 0 {
				mu.Lock()
				if collecting {
					buf.Write(b[:n])
					if chunk != nil {
						chunk(string(b[:n]))
					}
				}
				mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	exited := make(chan error, 1)
	go func() { exited <- c.Wait() }()

	var werr error
	select {
	case werr = <-exited:
	case <-ctx.Done():
		// The whole group: a pipeline's other commands and what it started.
		_ = syscall.Kill(-c.Process.Pid, syscall.SIGTERM)
		select {
		case werr = <-exited:
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
			werr = <-exited
		}
	}
	held := false
	select {
	case <-read:
	case <-time.After(lingerGrace):
		held = true // the reader goes on draining, so the process is not cut off
	}
	mu.Lock()
	collecting = false
	if held {
		buf.WriteString(lingering)
	}
	out := buf.String()
	mu.Unlock()

	// A nonzero exit is a result, not a transport failure: the traceback in
	// the output is what the model needs; err.Error() alone is "exit status 1".
	var ee *exec.ExitError
	if errors.As(werr, &ee) {
		out += fmt.Sprintf("\nerror: %v", werr)
		if ctx.Err() != nil {
			out += fmt.Sprintf(" (%v)", context.Cause(ctx))
		}
		return out, nil
	}
	return out, werr
}
