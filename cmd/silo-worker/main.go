package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/gen/silo/v1/silov1connect"
	"silo.agent/internal/masker"
	"silo.agent/internal/rpcx"
)

func main() {
	cp := os.Getenv("SILO_CP_URL")
	tok := os.Getenv("SILO_BOT_TOKEN")
	if cp == "" || tok == "" {
		log.Fatal("SILO_CP_URL and SILO_BOT_TOKEN required")
	}
	ws := os.Getenv("SILO_WORKSPACE")
	if ws == "" {
		ws = "/workspace"
	}
	sock := os.Getenv("SILO_WORKER_SOCK")
	if sock == "" {
		sock = "/var/run/silo/worker.sock"
	}
	_ = os.MkdirAll(filepath.Dir(sock), 0o755)
	_ = os.MkdirAll(ws, 0o755)

	client := silov1connect.NewBotWorkerClient(rpcx.H2CClient(2*time.Second), cp, connect.WithInterceptors(rpcx.Bearer(tok)))
	w := &worker{
		workspace: ws,
		mask:      masker.New(),
		pending:   map[string]*job{},
		rpc:       client,
	}
	w.mask.Add(tok)
	ensureToolsDir()
	go serveLocal(sock, w)
	go retryLoop("vnc", func() error { return w.vncOnce(client) })
	go retryLoop("console", func() error { return w.consoleOnce(client) })
	retryLoop("commands", func() error { return w.commands(client) })
}

type worker struct {
	workspace string
	mask      *masker.Masker
	mu        sync.Mutex
	sendMu    sync.Mutex
	pending   map[string]*job
	rpc       silov1connect.BotWorkerClient
	// shotSeq counts desktop captures. A command that bumps it (a Python or
	// terminal `look`) reports the fresh screen back on CmdDone.image so the
	// CP can attach pixels without a second round trip.
	shotSeq atomic.Int64
	// history is the workspace history store (history.go); histMu makes its
	// commands take turns, since they share one git index.
	history string
	histMu  sync.Mutex
	// kernels are the persistent Python sessions exec_python runs in.
	kernels kernels
	// artifacts is the artifact store (artifacts.go), opened on first use;
	// artMu makes its commands take turns.
	artifacts *artifactStore
	artMu     sync.Mutex
	// cwds is where each conversation's next terminal command starts.
	cwds map[string]string
	// jobs are the background jobs (jobs.go); stream is the open Commands
	// stream their updates go out on, nil between connections.
	jobs   jobTable
	stream *connect.BidiStreamForClient[v1.CmdEvent, v1.Cmd]
}

// screenDataURL reads the latest model-facing screenshot as a data: URL.
func (w *worker) screenDataURL() string {
	full, err := w.resolve(screenShot)
	if err != nil {
		return ""
	}
	raw, err := os.ReadFile(full)
	if err != nil || len(raw) == 0 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw)
}

func (w *worker) send(st *connect.BidiStreamForClient[v1.CmdEvent, v1.Cmd], ev *v1.CmdEvent) error {
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	return st.Send(ev)
}

func (w *worker) cancelJob(id string) bool {
	w.mu.Lock()
	j := w.pending[id]
	w.mu.Unlock()
	if j == nil {
		return false
	}
	j.cancel(nil)
	return true
}

func (w *worker) commands(client silov1connect.BotWorkerClient) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st := client.Commands(ctx)
	// ConnectRPC does not send bidi headers until the first Send. Without this
	// the CP never sees the worker until the 10s heartbeat tick.
	if err := w.send(st, &v1.CmdEvent{Body: &v1.CmdEvent_Heartbeat{Heartbeat: &v1.Heartbeat{}}}); err != nil {
		return err
	}
	// Background jobs report on this stream from now on, starting with
	// everything they are, so the CP knows what a restart lost.
	w.mu.Lock()
	w.stream = st
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		if w.stream == st {
			w.stream = nil
		}
		w.mu.Unlock()
	}()
	_ = w.send(st, &v1.CmdEvent{Body: &v1.CmdEvent_Jobs{Jobs: w.jobs.snapshot(w)}})
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_ = w.send(st, &v1.CmdEvent{Body: &v1.CmdEvent_Heartbeat{Heartbeat: &v1.Heartbeat{}}})
			}
		}
	}()
	for {
		cmd, err := st.Receive()
		if err != nil {
			return err
		}
		if open := cmd.GetOpenTunnel(); open != nil {
			// A tunnel is a stream of its own, not a command: no timeout, no CmdDone.
			go w.openTunnel(client, open.GetConnId(), int(open.GetPort()))
			continue
		}
		go w.run(st, cmd)
	}
}

func (w *worker) run(st *connect.BidiStreamForClient[v1.CmdEvent, v1.Cmd], cmd *v1.Cmd) {
	ctx, j := newJob(context.Background(), cmd.GetRunId(), cmdTimeout)
	defer j.end()
	w.mu.Lock()
	w.pending[cmd.GetId()] = j
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.pending, cmd.GetId())
		w.mu.Unlock()
	}()

	send := func(ev *v1.CmdEvent) {
		ev.Id = cmd.GetId()
		_ = w.send(st, ev)
	}
	shots := w.shotSeq.Load()
	stream := func(chunk string) {
		send(&v1.CmdEvent{Body: &v1.CmdEvent_Chunk{Chunk: &v1.OutputChunk{Text: validUTF8(w.mask.Apply(chunk))}}})
	}
	// A shell command's or a cell's output goes out in batches, its
	// progress lines lifted out; the model reads it shaped when it ends.
	shaped := cmdShaped(cmd)
	var filter *outFilter
	if shaped {
		filter = newOutFilter(stream, func(p *v1.Progress) {
			send(&v1.CmdEvent{Body: &v1.CmdEvent_Progress{Progress: p}})
		})
		stream = filter.Write
	}
	out, err := w.exec(ctx, cmd, stream)
	if filter != nil {
		filter.Close()
	}
	if shaped && err == nil {
		out = w.shapeResult(out)
	}
	if err != nil {
		send(&v1.CmdEvent{Body: &v1.CmdEvent_Error{Error: &v1.CmdError{Message: validUTF8(err.Error())}}})
		return
	}
	done := &v1.CmdDone{Result: w.cmdResult(cmd, out)}
	if w.shotSeq.Load() != shots && cmdTakesShot(cmd) {
		done.Image = w.screenDataURL()
	}
	send(&v1.CmdEvent{Body: &v1.CmdEvent_Done{Done: done}})
}

// cmdResult is what a command answers: masked, except an artifact read,
// whose bytes the control plane hashes against the id it asked for.
func (w *worker) cmdResult(cmd *v1.Cmd, out string) string {
	if _, raw := cmd.GetBody().(*v1.Cmd_ArtifactRead); raw {
		return out
	}
	return validUTF8(w.mask.Apply(out))
}

// cmdShaped reports whether a command's output is a program's, streamed and
// shaped (shapeResult) rather than a tool's own answer.
func cmdShaped(cmd *v1.Cmd) bool {
	switch cmd.GetBody().(type) {
	case *v1.Cmd_ExecPython, *v1.Cmd_Terminal:
		return true
	}
	return false
}

// cmdTakesShot reports whether a command can take a desktop look as a side
// effect. Cmd_Look already returns the image in its result JSON.
func cmdTakesShot(cmd *v1.Cmd) bool {
	switch cmd.GetBody().(type) {
	case *v1.Cmd_ExecPython, *v1.Cmd_Terminal:
		return true
	default:
		return false
	}
}

// validUTF8 replaces invalid UTF-8 so protobuf string fields stay marshalable.
// Command output (a docx dump, terminal bytes) can carry arbitrary bytes.
func validUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return strings.ToValidUTF8(s, "\uFFFD")
}

func (w *worker) exec(ctx context.Context, cmd *v1.Cmd, chunk func(string)) (string, error) {
	switch b := cmd.GetBody().(type) {
	case *v1.Cmd_Terminal:
		return w.shell(ctx, cmd.GetRunId(), b.Terminal.GetSession(), b.Terminal.GetCommand(), chunk)
	case *v1.Cmd_JobStart:
		return w.startJob(ctx, cmd.GetRunId(), b.JobStart)
	case *v1.Cmd_JobStop:
		return w.stopJob(b.JobStop.GetJobId())
	case *v1.Cmd_JobWatch:
		return w.watchJob(b.JobWatch)
	case *v1.Cmd_ExecPython:
		return w.python(ctx, cmd.GetRunId(), b.ExecPython.GetSession(), b.ExecPython.GetCode(), chunk)
	case *v1.Cmd_FileRead:
		return w.readFileSlice(b.FileRead.GetPath(), int(b.FileRead.GetOffset()), int(b.FileRead.GetLimit()))
	case *v1.Cmd_FileWrite:
		p, err := w.anywhere(b.FileWrite.GetPath())
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", err
		}
		return "ok", os.WriteFile(p, []byte(b.FileWrite.GetContent()), 0o644)
	case *v1.Cmd_FilePatch:
		p, err := w.anywhere(b.FilePatch.GetPath())
		if err != nil {
			return "", err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		s := string(raw)
		old := b.FilePatch.GetOldText()
		n := strings.Count(s, old)
		if n == 0 {
			return "", errors.New("old_text not found")
		}
		if n > 1 {
			return "", fmt.Errorf("old_text matches %d times; make it unique", n)
		}
		s = strings.Replace(s, old, b.FilePatch.GetNewText(), 1)
		return "ok", os.WriteFile(p, []byte(s), 0o644)
	case *v1.Cmd_Grep:
		return w.grep(ctx, b.Grep)
	case *v1.Cmd_Cancel:
		w.cancelJob(b.Cancel.GetCmdId())
		return "ok", nil
	case *v1.Cmd_DirList:
		return w.listDir(b.DirList.GetPath())
	case *v1.Cmd_BrowseFile:
		return w.browseFile(b.BrowseFile.GetPath(), b.BrowseFile.GetLimit())
	case *v1.Cmd_Walk:
		return w.walk(b.Walk.GetPath(), int(b.Walk.GetMaxFiles()))
	case *v1.Cmd_Extract:
		return w.extract(ctx, b.Extract.GetPath(), b.Extract.GetMaxBytes(), b.Extract.GetOcr())
	case *v1.Cmd_Render:
		return render(ctx, b.Render)
	case *v1.Cmd_ReadDoc:
		return readDoc(ctx, b.ReadDoc)
	case *v1.Cmd_Checkpoint:
		return w.checkpoint(ctx, b.Checkpoint)
	case *v1.Cmd_Changes:
		return w.changes(ctx, b.Changes)
	case *v1.Cmd_ChangeFiles:
		return w.changeFiles(ctx, b.ChangeFiles)
	case *v1.Cmd_ChangePatch:
		return w.changePatch(ctx, b.ChangePatch)
	case *v1.Cmd_Restore:
		return w.restore(ctx, b.Restore)
	case *v1.Cmd_ArtifactPin:
		return w.artifactPin(ctx, b.ArtifactPin)
	case *v1.Cmd_ArtifactRead:
		return w.artifactRead(b.ArtifactRead)
	case *v1.Cmd_ArtifactForget:
		return w.artifactForget(b.ArtifactForget)
	case *v1.Cmd_Mkdir:
		return w.mkdir(b.Mkdir.GetPath())
	case *v1.Cmd_Remove:
		return w.remove(b.Remove.GetPath())
	case *v1.Cmd_PutFile:
		return w.putFile(b.PutFile.GetPath(), b.PutFile.GetData())
	case *v1.Cmd_SyncTools:
		return w.syncTools(b.SyncTools.GetStubs())
	case *v1.Cmd_SyncSkills:
		return w.syncSkills(b.SyncSkills.GetFiles())
	case *v1.Cmd_EnsureChrome:
		return w.ensureChrome(ctx)
	case *v1.Cmd_Look:
		return w.look(ctx)
	case *v1.Cmd_Click:
		return w.click(ctx, b.Click)
	case *v1.Cmd_Type:
		return w.typeText(ctx, b.Type.GetText())
	case *v1.Cmd_Key:
		return w.key(ctx, b.Key.GetName())
	case *v1.Cmd_Scroll:
		return w.scroll(ctx, b.Scroll)
	default:
		return "", errors.New("unknown cmd")
	}
}
