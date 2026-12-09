package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"silo.agent/internal/app/chats"
	"silo.agent/internal/app/toolarg"
	"silo.agent/internal/app/workspace"
	"silo.agent/internal/db"
	"silo.agent/internal/textx"
)

// ShownKind is the thread event of a widget shown in a chat: its body is a
// Shown. No replay reads it; the Bot knows what it showed from the call's
// answer.
const ShownKind = "widget"

// ShownKinds are the widget kinds a chat can show: the ones that are only a
// drawing of their data. A note is the reply's own markdown, a checklist and
// ideas need the board behind them, and an app is an artifact.
var ShownKinds = map[string]bool{
	"stat": true, "chart": true, "list": true, "table": true,
	"timeline": true, "status": true, "progress": true, MapKind: true,
}

func shownNames() []string {
	out := make([]string, 0, len(ShownKinds))
	for k := range ShownKinds {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Shown is a widget as a chat shows it: the kind, its settings and its data
// as they were when it was shown. It is not on the Dashboard and nothing
// refreshes it.
type Shown struct {
	Kind   string          `json:"kind"`
	Title  string          `json:"title"`
	Source string          `json:"source,omitempty"`
	Spec   json.RawMessage `json:"spec"`
	Data   json.RawMessage `json:"data"`
}

// snapshot checks a widget to show and answers it as it will be kept: a kind
// a chat shows, a title, data in the kind's shape, and a spec with no actions
// (nothing outside the Dashboard runs a widget's code).
func snapshot(kind, title, source string, data, spec any) (Shown, error) {
	kind = strings.TrimSpace(kind)
	if !ShownKinds[kind] {
		return Shown{}, fmt.Errorf("kind %q: a chat shows %s", kind, strings.Join(shownNames(), ", "))
	}
	title = textx.ClipRunes(strings.ReplaceAll(strings.TrimSpace(title), "\n", " "), titleMax)
	if title == "" {
		return Shown{}, errors.New("title required")
	}
	d, err := object(data, "data", dataMax)
	if err != nil {
		return Shown{}, err
	}
	if d == "{}" {
		return Shown{}, errors.New("data required, in the kind's shape")
	}
	if err := checkData(kind, d); err != nil {
		return Shown{}, err
	}
	sp := "{}"
	if spec != nil {
		if sp, err = object(spec, "spec", dataMax); err != nil {
			return Shown{}, err
		}
		m := map[string]any{}
		_ = json.Unmarshal([]byte(sp), &m)
		delete(m, "actions")
		b, _ := json.Marshal(m)
		sp = string(b)
	}
	return Shown{
		Kind: kind, Title: title, Source: textx.ClipRunes(strings.TrimSpace(source), 60),
		Spec: json.RawMessage(sp), Data: json.RawMessage(d),
	}, nil
}

// ReadShown reads a widget file (a Shown as JSON) as the artifact store
// found it, holding it to what show_widget itself takes: its title and the
// snapshot as it is drawn. The file is the Bot's, so nothing in it is
// believed unchecked.
func ReadShown(raw []byte) (string, []byte, error) {
	var in struct {
		Kind   string `json:"kind"`
		Title  string `json:"title"`
		Source string `json:"source"`
		Spec   any    `json:"spec"`
		Data   any    `json:"data"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", nil, errors.New("a widget file is JSON: {kind, title, data, spec?, source?}")
	}
	w, err := snapshot(in.Kind, in.Title, in.Source, in.Data, in.Spec)
	if err != nil {
		return "", nil, err
	}
	b, _ := json.Marshal(w)
	return w.Title, b, nil
}

// showWidget draws a widget in the chat the run answers in, once, with the
// data given: the Dashboard's drawing without a row, a probe or actions. With
// keep it is also an artifact: the snapshot is written to the workspace and
// handed over as a widget card, versioned like any other artifact.
func (s *Service) showWidget(ctx context.Context, bot *db.Bot, runID string, args map[string]any) (string, error) {
	w, err := snapshot(toolarg.Str(args, "kind"), toolarg.Str(args, "title"), toolarg.Str(args, "source"), args["data"], args["spec"])
	if err != nil {
		return "", err
	}
	var ch db.Chat
	if id := s.host.ChatOfRun(runID); id != "" {
		s.db.Where("id = ? AND bot_id = ?", id, bot.ID).Limit(1).Find(&ch)
	}
	if !chats.Web(&ch) {
		return "", errors.New("nobody reads this conversation in Silo, so a widget cannot be drawn here: say it in words, or put it on the Dashboard with put_widget")
	}
	body, _ := json.Marshal(w)
	if keep := strings.TrimSpace(toolarg.Str(args, "keep")); keep != "" {
		rel := workspace.Rel(keep)
		if rel == "" {
			return "", errors.New("keep is a workspace path for the kept widget, like reports/sightings")
		}
		return s.host.KeepWidget(ctx, bot, runID, rel, w.Title, body)
	}
	s.host.Emit(bot.ID, ch.ID, runID, ShownKind, string(body), "")
	out, _ := json.Marshal(map[string]any{"shown": true, "kind": w.Kind, "title": w.Title})
	return string(out), nil
}
