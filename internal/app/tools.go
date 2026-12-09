package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/app/artifact"
	"silo.agent/internal/app/run"
	"silo.agent/internal/app/tool"
	"silo.agent/internal/app/workspace"
	"silo.agent/internal/db"
	"silo.agent/internal/desktop"
	"silo.agent/internal/hub"
	"silo.agent/internal/ids"
	"silo.agent/internal/llm"
)

// newTools builds the tool engine: the built-in definitions plus the Bot's
// connectors as a per-Bot source. Both ways a tool is reached — a chat tool
// call (execTool) and Python through the worker (CallTool) — run through it.
func (a *App) newTools() *tool.Engine {
	e := tool.New(a)
	e.Expose = func() []string { return a.cfg().Tools.ExposeCompletion }
	e.Filter = a
	e.Register(a.toolDefs()...)
	if a.Connectors != nil {
		e.AddSource(a.Connectors)
	}
	return e
}

// toolsFor is the completion tool list for a run: every tool exposed to the
// model and enabled for this Bot, minus the lead-only ones for a subagent.
func (a *App) toolsFor(botID string, origin *run.Origin) []llm.Tool {
	return tool.LLM(a.Tools.Offered(botID, isSubagent(origin)))
}

func isSubagent(origin *run.Origin) bool { return origin != nil && origin.Subagent != nil }

// runTools is a run's completion tools: the list sent to the model and the
// definitions its calls resolve to. Built once per run, so a call does not
// rebuild every connector's tool list to find its own.
type runTools struct {
	list   []llm.Tool
	byName map[string]*tool.Def
}

func (a *App) runToolsFor(botID string, origin *run.Origin) runTools {
	defs := a.Tools.Offered(botID, isSubagent(origin))
	if p := profileOf(origin); p != nil {
		defs = a.Tools.Pick(botID, p.Tools)
	}
	rt := runTools{list: tool.LLM(defs), byName: make(map[string]*tool.Def, len(defs))}
	for i := range defs {
		rt.byName[defs[i].Name] = &defs[i]
	}
	return rt
}

// execTool runs one tool call the model made: the completion surface. def is
// the definition its name resolved to (toolDef), nil when there is none.
func (a *App) execTool(ctx context.Context, def *tool.Def, botID, chatID, runID, name, argsJSON string, origin *run.Origin) (string, string, error) {
	if def == nil {
		return "", "", fmt.Errorf("unknown tool %s", name)
	}
	var bot db.Bot
	if err := a.DB.First(&bot, "id = ?", botID).Error; err != nil {
		return "", "", errors.New("unknown bot")
	}
	var args map[string]any
	if strings.TrimSpace(argsJSON) != "" {
		// Running a cut-off call with no arguments would answer with a
		// misleading "x required"; the model can fix its JSON.
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return "", "", fmt.Errorf("the arguments are not valid JSON (%v); call %s again with a complete JSON object", err, name)
		}
	}
	res, err := a.Tools.Run(ctx, &tool.Call{
		Surface: tool.Completion, Bot: &bot, ChatID: chatID, RunID: runID, Subagent: isSubagent(origin),
		Picked: profileOf(origin) != nil, Def: def, Args: args, ArgsJSON: argsJSON,
	})
	return res.Text, res.Image, err
}

// toolDef is the definition behind a completion tool name for one Bot. Nil
// when the model made the name up.
func (a *App) toolDef(botID, name string) *tool.Def {
	d, _ := a.Tools.ByName(botID, name)
	return d
}

// --- handler helpers ---

// text adapts a handler that only returns text.
func text(fn func(ctx context.Context, c *tool.Call) (string, error)) tool.Handler {
	return func(ctx context.Context, c *tool.Call) (tool.Result, error) {
		out, err := fn(ctx, c)
		return tool.Result{Text: out}, err
	}
}

// onWorker is a tool that is one command on the Bot's machine. done shapes the
// worker's answer; nil passes its output (and any screenshot it took) through.
func (a *App) onWorker(build func(c *tool.Call) *v1.Cmd, done func(c *tool.Call, out hub.Result) tool.Result) tool.Handler {
	return func(ctx context.Context, c *tool.Call) (tool.Result, error) {
		cmd := build(c)
		cmd.Id, cmd.RunId = ids.New(), c.RunID
		log.Printf("exec %s bot=%s run=%s", c.Def.Name, c.Bot.ID, c.RunID)
		if !a.Hub.WaitConnected(ctx, c.Bot.ID, 90*time.Second) {
			return tool.Result{}, errors.New("the Bot machine is not running yet")
		}
		// The run's first tool that can change files takes the snapshot its
		// changes are diffed against.
		if c.Def.Writes {
			a.Changes.Begin(ctx, c.Bot.ID, c.RunID)
		}
		a.mu.Lock()
		a.cmdRun[cmd.Id] = c.RunID
		a.mu.Unlock()
		defer func() {
			a.mu.Lock()
			delete(a.cmdRun, cmd.Id)
			a.mu.Unlock()
		}()
		out, err := a.Hub.ExecResult(ctx, c.Bot.ID, cmd)
		if err != nil {
			return tool.Result{}, err
		}
		if done != nil {
			return done(c, out), nil
		}
		// Python/terminal commands may have taken a desktop look; the worker
		// reports the fresh screenshot as a data: URL on the done event.
		return tool.Result{Text: out.Out, Image: out.Image}, nil
	}
}

// chromeGate refuses a cell that would drive the desktop Chromium while the
// owner has paused the desktop, before anybody is asked to approve it.
func (a *App) chromeGate(c *tool.Call) error {
	if c.Bot == nil || !desktop.WantsChromium(c.Str("code")) {
		return nil
	}
	return a.Pause.Check(c.Bot.ID)
}

// withChrome opens the desktop Chromium first when the code is about to drive
// it through Playwright.
func (a *App) withChrome(next tool.Handler) tool.Handler {
	return func(ctx context.Context, c *tool.Call) (tool.Result, error) {
		if desktop.WantsChromium(c.Str("code")) {
			if !a.Hub.WaitConnected(ctx, c.Bot.ID, 90*time.Second) {
				return tool.Result{}, errors.New("the Bot machine is not running yet")
			}
			if err := a.ensureChrome(ctx, c.Bot.ID, c.RunID); err != nil {
				return tool.Result{}, err
			}
		}
		return next(ctx, c)
	}
}

// pySession is the persistent Python interpreter a run's exec_python calls
// share; empty (a throwaway interpreter) for a call no live run made.
func (a *App) pySession(runID string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if lr := a.runs[runID]; lr != nil {
		return lr.pySession
	}
	return ""
}

// fileChanged tells Knowledge a workspace file was written or removed.
func (a *App) fileChanged(c *tool.Call, out hub.Result) tool.Result {
	if workspace.Outside(c.Str("path")) {
		return tool.Result{Text: out.Out, Image: out.Image}
	}
	a.Knowledge.Dirty(c.Bot.ID, relPath(c))
	return tool.Result{Text: out.Out, Image: out.Image}
}

// artifactTool pins a workspace path and shows it as a card in the run's
// thread. It gates itself: an app asking for the network needs a second rule.
func (a *App) artifactTool(ctx context.Context, c *tool.Call) (tool.Result, error) {
	if c.RunID == "" {
		// An orphan call has no thread to hold the card.
		return tool.Result{}, errors.New("artifact needs a live chat run; this process is not attached to one")
	}
	out, err := a.Artifacts.Tool(ctx, c.Bot, c.RunID, c.ArgsJSON)
	if err != nil {
		return tool.Result{}, err
	}
	res := tool.Result{Text: out}
	if c.Structured() {
		res.Data = `{"ok":true}`
	}
	return res, nil
}

// recallTool searches memories: lines for the model, rows for Python.
func (a *App) recallTool(ctx context.Context, c *tool.Call) (string, error) {
	if !c.Structured() {
		return a.Memory.RecallTool(ctx, c.Bot.ID, c.Str("query"), c.Int("limit"), c.Picked)
	}
	rows, err := a.Memory.Recall(ctx, c.Bot.ID, c.Str("query"), c.Int("limit"), false)
	if err != nil {
		return "", err
	}
	type found struct {
		ID        string  `json:"id"`
		Content   string  `json:"content"`
		Kind      string  `json:"kind"`
		CreatedAt string  `json:"created_at"`
		Distance  float64 `json:"distance"`
	}
	out := struct {
		Memories []found `json:"memories"`
	}{Memories: []found{}}
	for _, r := range rows {
		out.Memories = append(out.Memories, found{r.ID, r.Content, r.Kind, r.CreatedAt.Format(time.RFC3339), r.Distance})
	}
	b, err := json.Marshal(out)
	return string(b), err
}

// --- argument checks and titles ---

// relPath is the path argument relative to /workspace.
func relPath(c *tool.Call) string { return workspace.Rel(c.Str("path")) }

// anyPath is the path of a tool that reaches the whole machine: relative to
// the workspace by default, an absolute path elsewhere as given.
func anyPath(c *tool.Call) string { return workspace.Anywhere(c.Str("path")) }

// needPath is the check of a tool that works only inside the workspace. An
// absolute path elsewhere is refused in words: read as a workspace path it
// would name another file.
func needPath(c *tool.Call) error {
	if workspace.Outside(c.Str("path")) {
		return fmt.Errorf("%s is outside /workspace, and %s works only inside it", strings.TrimSpace(c.Str("path")), c.Def.Name)
	}
	if relPath(c) == "" {
		return errors.New("path required")
	}
	return nil
}

func needKey(c *tool.Call) error {
	if keyName(c) == "" {
		return errors.New("key required")
	}
	return nil
}

// keyName is the key a key call presses: name from Python, text from the
// desktop chat tool.
func keyName(c *tool.Call) string {
	if n := c.Str("name"); n != "" {
		return n
	}
	return c.Str("text")
}

func checkPoint(c *tool.Call) error {
	return desktop.CheckPoint(c.Int("x"), c.Int("y"))
}

func checkScroll(c *tool.Call) error {
	if err := checkPoint(c); err != nil {
		return err
	}
	if c.Int("dy") == 0 {
		return errors.New("dy required")
	}
	return nil
}

// grepHits is the grep result cap: what was asked for, else 80.
func grepHits(c *tool.Call) int {
	if n := c.Int("max_hits"); n > 0 {
		return n
	}
	return 80
}

func desktopTitle(c *tool.Call) string { return callTitle("Desktop", c.Def.Action) }

func channelTitle(c *tool.Call) string {
	if name := strings.TrimSpace(c.Str("channel")); name != "" {
		return "Send to " + name
	}
	return "Send to channel"
}

func jsonLooksComplete(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	var v any
	return json.Unmarshal([]byte(s), &v) == nil
}

// KeepWidget is show_widget's keep: the snapshot is written to the Bot's
// workspace and handed over through the artifact tool as a widget, under the
// artifact rule, so it is a card with versions like any other artifact.
func (a *App) KeepWidget(ctx context.Context, bot *db.Bot, runID, rel, title string, body []byte) (string, error) {
	if !strings.HasSuffix(strings.ToLower(rel), artifact.WidgetSuffix) {
		rel += artifact.WidgetSuffix
	}
	if err := a.Workspace.Put(ctx, bot.ID, rel, body); err != nil {
		return "", fmt.Errorf("keeping the widget needs the machine: %w", err)
	}
	args, _ := json.Marshal(map[string]any{"path": rel, "title": title, "kind": artifact.TypeWidget})
	note, err := a.Artifacts.Tool(ctx, bot, runID, string(args))
	if err != nil {
		return "", err
	}
	out, _ := json.Marshal(map[string]any{"shown": true, "kept": rel, "title": title, "note": note})
	return string(out), nil
}
