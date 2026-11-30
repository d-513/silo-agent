package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"time"

	"connectrpc.com/connect"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/channels"
	"silo.agent/internal/db"
	"silo.agent/internal/hub"
	"silo.agent/internal/security"
	"silo.agent/internal/tunnel"
)

func (a *App) Commands(ctx context.Context, stream *connect.BidiStream[v1.CmdEvent, v1.Cmd]) error {
	bot := currentBot(ctx)
	sess := a.Hub.Attach(bot.ID)
	defer a.Hub.Detach(bot.ID, sess)
	log.Printf("worker connected bot=%s", bot.ID)
	go a.Connectors.PushTools(bot.ID)
	go a.Skills.Push(bot.ID)

	errc := make(chan error, 1)
	go func() {
		for {
			ev, err := stream.Receive()
			if err != nil {
				errc <- err
				return
			}
			switch b := ev.GetBody().(type) {
			case *v1.CmdEvent_Heartbeat:
			case *v1.CmdEvent_Chunk:
				runID := a.runOfCmd(ev.GetId())
				a.Emit(bot.ID, a.ChatOfRun(runID), runID, "tool_chunk", b.Chunk.GetText(), "")
			case *v1.CmdEvent_Progress:
				if runID := a.runOfCmd(ev.GetId()); runID != "" {
					b, _ := json.Marshal(b.Progress)
					a.Emit(bot.ID, a.ChatOfRun(runID), runID, toolProgressKind, string(b), "")
				}
			case *v1.CmdEvent_Job:
				a.jobUpdated(bot.ID, b.Job)
			case *v1.CmdEvent_Jobs:
				go a.jobsSeen(bot.ID, b.Jobs)
			case *v1.CmdEvent_Done:
				sess.Resolve(ev.GetId(), a.Mask(bot.ID).Apply(b.Done.GetResult()), b.Done.GetImage(), nil)
			case *v1.CmdEvent_Error:
				sess.Resolve(ev.GetId(), "", "", errors.New(b.Error.GetMessage()))
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-errc:
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		case cmd := <-sess.Send:
			if err := stream.Send(cmd); err != nil {
				return err
			}
		}
	}
}

func (a *App) runOfCmd(cmdID string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cmdRun[cmdID]
}

func (a *App) ChatOfRun(runID string) string {
	if runID == "" {
		return ""
	}
	var r db.Run
	if a.DB.First(&r, "id = ?", runID).Error != nil {
		return ""
	}
	return r.ChatID
}

// callRun resolves the run a worker-side call (silo_runtime / CallTool /
// GetSecret) claims via SILO_RUN_ID. The call is attributed to a chat only
// while that run is live on this Bot. No run id, an unknown one, another
// Bot's, or a finished run (a background process that outlived its command,
// a script started from the Console) makes it an orphan: it still runs under
// the Bot's rules, but its events and approval belong to no chat.
//
// It reads the run row, not a.runs: the two agree, because a run leaves
// a.runs and its row leaves running together (cancelRuns writes both; finish
// writes the row only while running), and a run runs no tool in the moment
// between closeInbox and finish. The row is also what a worker test sets to
// stand for a command still running (apptest.LiveRun).
func (a *App) callRun(botID, runID string) string {
	if runID == "" {
		return ""
	}
	var r db.Run
	a.DB.Select("id", "status").Where("id = ? AND bot_id = ?", runID, botID).Limit(1).Find(&r)
	if r.ID == "" || r.Status != "running" {
		return ""
	}
	return r.ID
}

func (a *App) GetSecret(ctx context.Context, req *connect.Request[v1.SecretReq]) (*connect.Response[v1.SecretRes], error) {
	bot := currentBot(ctx)
	name := req.Msg.GetName()
	if channels.IsSecretName(name) {
		return connect.NewResponse(&v1.SecretRes{Error: "unknown secret"}), nil
	}
	var sec db.Secret
	if err := a.DB.First(&sec, "bot_id = ? AND name = ?", bot.ID, name).Error; err != nil {
		return connect.NewResponse(&v1.SecretRes{Error: "unknown secret"}), nil
	}
	runID := a.callRun(bot.ID, req.Msg.GetRunId())
	tool := security.Key(security.Secrets, name)
	title := security.Describe(security.Secrets, name, argsJSON(name)).Title
	a.Emit(bot.ID, a.ChatOfRun(runID), runID, "call", title, tool)
	if _, err := a.AuthorizeAction(ctx, bot, runID, security.Secrets, name, argsJSON(name), ""); err != nil {
		a.emitCallDone(bot.ID, runID, tool, err.Error())
		return connect.NewResponse(&v1.SecretRes{Error: err.Error()}), nil
	}
	now := time.Now()
	sec.LastUsedAt = &now
	a.DB.Save(&sec)
	// A surrogate secret never leaves the real value: the box gets the
	// stand-in, which the network filter swaps for the real one only on the
	// way to the allowed hosts. A box the filter does not stand in front of
	// (the filter off, or a box made before it was on) gets the real value:
	// nothing would swap the stand-in back. Mask both so neither shows up in
	// the log.
	val := sec.Value
	if sec.Mode == "surrogate" && sec.Surrogate != "" && a.Egress.Filters(ctx, bot.ID, bot.ContainerID) {
		val = sec.Surrogate
	}
	a.Mask(bot.ID).Add(sec.Value)
	if sec.Surrogate != "" {
		a.Mask(bot.ID).Add(sec.Surrogate)
	}
	a.emitCallDone(bot.ID, runID, tool, "ok")
	return connect.NewResponse(&v1.SecretRes{Value: val}), nil
}

func (a *App) dropWaiter(id string) {
	a.mu.Lock()
	delete(a.approvals, id)
	a.mu.Unlock()
}

func (a *App) waitSession(botID string) *hub.Session {
	for i := 0; i < 80; i++ {
		if s := a.Hub.Get(botID); s != nil {
			return s
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

func (a *App) VNC(ctx context.Context, stream *connect.BidiStream[v1.Frame, v1.Frame]) error {
	bot := currentBot(ctx)
	sess := a.waitSession(bot.ID)
	if sess == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("no command session"))
	}
	log.Printf("vnc worker waiting bot=%s", bot.ID)
	errc := make(chan error, 1)
	go func() {
		for {
			fr, err := stream.Receive()
			if err != nil {
				errc <- err
				return
			}
			if len(fr.GetData()) == 0 {
				continue
			}
			if err := sess.PushBrowser(ctx, fr.GetData()); err != nil {
				errc <- err
				return
			}
		}
	}()
	for {
		if err := sess.WaitViewer(ctx); err != nil {
			return err
		}
		gone := sess.ViewerGone()
		select {
		case <-gone:
			continue
		default:
		}
		_, toWorker := sess.Pipes()
		if !sess.HasViewer() {
			continue
		}
		if err := stream.Send(&v1.Frame{}); err != nil {
			return err
		}
		log.Printf("vnc worker stream bot=%s viewer", bot.ID)
		gone = sess.ViewerGone()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-sess.Done():
				return hub.ErrClosed
			case <-gone:
				return nil
			case err := <-errc:
				if errors.Is(err, io.EOF) {
					return nil
				}
				return err
			case b := <-toWorker:
				if len(b) == 0 {
					continue
				}
				if err := stream.Send(&v1.Frame{Data: b}); err != nil {
					return err
				}
			}
		}
	}
}

func (a *App) Console(ctx context.Context, stream *connect.BidiStream[v1.ConsoleIO, v1.ConsoleIO]) error {
	bot := currentBot(ctx)
	sess := a.waitSession(bot.ID)
	if sess == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("no command session"))
	}
	log.Printf("console worker waiting bot=%s", bot.ID)
	errc := make(chan error, 1)
	go func() {
		for {
			fr, err := stream.Receive()
			if err != nil {
				errc <- err
				return
			}
			if len(fr.GetData()) == 0 && fr.GetRows() == 0 && fr.GetCols() == 0 {
				continue
			}
			if err := sess.PushConsole(ctx, hub.ConsoleMsg{Data: fr.GetData(), Rows: fr.GetRows(), Cols: fr.GetCols()}); err != nil {
				errc <- err
				return
			}
		}
	}()
	for {
		if err := sess.WaitConsole(ctx); err != nil {
			return err
		}
		gone := sess.ConsoleGone()
		select {
		case <-gone:
			continue
		default:
		}
		_, toWorker := sess.ConsolePipes()
		if !sess.HasConsole() {
			continue
		}
		if err := stream.Send(&v1.ConsoleIO{}); err != nil {
			return err
		}
		log.Printf("console worker stream bot=%s viewer", bot.ID)
		gone = sess.ConsoleGone()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-sess.Done():
				return hub.ErrClosed
			case <-gone:
				return nil
			case err := <-errc:
				if errors.Is(err, io.EOF) {
					return nil
				}
				return err
			case m := <-toWorker:
				msg := &v1.ConsoleIO{Data: m.Data, Rows: m.Rows, Cols: m.Cols}
				if len(msg.Data) == 0 && msg.Rows == 0 && msg.Cols == 0 {
					continue
				}
				if err := stream.Send(msg); err != nil {
					return err
				}
			}
		}
	}
}

// Tunnel is the worker's side of one proxied connection: it claims the dial the
// CP queued with OpenTunnel (named by the first frame), and from then on the
// stream is the conn the proxy talks HTTP over. It returns when the conn closes.
func (a *App) Tunnel(ctx context.Context, stream *connect.BidiStream[v1.TunnelFrame, v1.TunnelFrame]) error {
	bot := currentBot(ctx)
	sess := a.Hub.Get(bot.ID)
	if sess == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("no command session"))
	}
	first, err := stream.Receive()
	if err != nil {
		return err
	}
	deliver, ok := sess.ClaimTunnel(first.GetConnId())
	if !ok {
		return connect.NewError(connect.CodeNotFound, errors.New("unknown or expired tunnel"))
	}
	if msg := first.GetError(); msg != "" {
		deliver(nil, errors.New(msg))
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// connect forbids Send once the handler has returned, but the conn's write
	// goroutine can outlive a closed conn. The guard waits out an in-flight Send
	// before returning (bounded: a Send stuck on a stalled worker must not hold
	// the handler forever) and refuses any later one.
	send := make(chan struct{}, 1)
	finished := false
	defer func() {
		select {
		case send <- struct{}{}:
			finished = true
			<-send
		case <-time.After(5 * time.Second):
		}
	}()
	deliver(tunnel.New(tunnel.Funcs{
		SendFn: func(b []byte) error {
			send <- struct{}{}
			defer func() { <-send }()
			if finished {
				return io.ErrClosedPipe
			}
			return stream.Send(&v1.TunnelFrame{Data: b})
		},
		RecvFn: func() ([]byte, error) {
			fr, err := stream.Receive()
			if err != nil {
				return nil, err
			}
			return fr.GetData(), nil
		},
		CloseFn: func() error {
			cancel()
			return nil
		},
	}), nil)
	select {
	case <-ctx.Done():
	case <-sess.Done():
	}
	return nil
}

// ruleDecision is the call rule in effect for an action: the owner's row (the
// action's, then the connector's *) layered with the operator's, then the
// catalog's default, then fallback (what the tool's definition says). Nothing
// is unanswered: an unknown action asks.
func (a *App) ruleDecision(botID, conn, action, fallback string) string {
	if d, ok := a.layeredDecision(botID, conn, action); ok {
		return d
	}
	if d, ok := security.Default(conn, action); ok {
		return d
	}
	if fallback != "" {
		return fallback
	}
	return security.Ask
}

// ruleOutput is the output rule in effect for an action: the owner's, layered
// with the operator's, then the catalog's default, then fallback (what the
// tool's definition says). Nothing is left unchecked by accident: an action
// the catalog does not know is checked.
func (a *App) ruleOutput(botID, conn, action, fallback string) string {
	if o, ok := a.layeredOutput(botID, conn, action); ok {
		return security.Output(o)
	}
	if d, ok := security.DefaultOutput(conn, action); ok {
		return d
	}
	return security.Output(fallback)
}

func (a *App) emitCallDone(botID, runID, tool, body string) {
	a.Emit(botID, a.ChatOfRun(runID), runID, "call_result", body, tool)
}

// audit adds a line to the Bot's timeline: the run it belongs to, who decided
// it and what was decided.
func (a *App) audit(bot *db.Bot, runID, actor, action, decision string) {
	a.Audit.Record(bot, runID, actor, action, decision)
}
