package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The ChatGPT plan provider: OpenAI's models on a person's ChatGPT plan,
// through Sign in with ChatGPT (chatgpt_auth.go) and the public Responses
// API. The route takes only what OpenAI lists for it: store false, stream
// true, the whole history in input every time, the system prompt as
// instructions, function tools; no max_output_tokens, temperature or
// previous_response_id (siwc/token-sharing-open-source/preview-limitations).

// chatgptWarning is shown above the provider's settings: what OpenAI says
// the flow is for, and whose plan pays.
const chatgptWarning = "OpenAI offers ChatGPT plan use to open-source and locally hosted apps; a paid or remotely hosted service needs its approval first. Silo is open source and runs on your own server, not as a service. The plan is the signed-in account's: everyone on this instance and every Bot that works unattended (automations, a Heartbeat, channels) spends it. On Plus the five-hour limit is shared with every other app on the plan. See and cap Silo's share in ChatGPT → Settings → Usage."

func newChatGPT(s Settings) (Client, error) {
	dir := s.Get("dir")
	if dir == "" {
		dir = filepath.Join("data", "chatgpt")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(s.Get("base_url"), "/")
	if base == "" {
		base = chatgptResource
	}
	// issuer is for tests: OpenAI's sign-in is the only one there is.
	issuer := s.Get("issuer")
	if issuer == "" {
		issuer = chatgptIssuer
	}
	return &chatgptClient{store: chatgptStoreFor(abs, issuer), base: base}, nil
}

type chatgptClient struct {
	store *chatgptStore
	base  string
}

var chatgptStreamHTTP = &http.Client{}

// chatgptDropped are request fields OpenAI refused on this route, per model,
// so a request is not sent again with them (error.param of
// subscription_sharing_unsupported_capability).
var chatgptDropped = struct {
	sync.Mutex
	m map[string]map[string]bool
}{m: map[string]map[string]bool{}}

// chatgptDroppable are the fields Silo sends that it can do without.
var chatgptDroppable = []string{"prompt_cache_key", "include", "reasoning.summary", "reasoning", "parallel_tool_calls"}

func (c *chatgptClient) Stream(ctx context.Context, req Request) (Stream, error) {
	token, err := c.store.token(ctx, "")
	if err != nil {
		return nil, err
	}
	model := req.Model
	renewed := false
	for try := 0; ; try++ {
		body := c.body(req)
		res, err := c.post(ctx, "/responses", token, body)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusOK {
			return newResponsesStream(res.Body), nil
		}
		ae := readChatGPTError(res)
		switch {
		case !renewed && res.StatusCode == http.StatusUnauthorized:
			// The access token may have been refused before it ran out:
			// renewed once, and asked again.
			renewed = true
			fresh, rerr := c.store.token(ctx, token)
			if rerr != nil {
				return nil, rerr
			}
			if fresh == token {
				return nil, ae
			}
			token = fresh
		case try < 3 && ae.Code == "subscription_sharing_unsupported_capability" && c.drop(model, ae.Param):
		case try < 3 && (ae.Code == "subscription_sharing_usage_unavailable" || ae.Code == "subscription_sharing_user_unavailable" || (res.StatusCode == http.StatusServiceUnavailable && ae.Code == "")):
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(1+try*2) * time.Second):
			}
		default:
			return nil, ae
		}
	}
}

// drop takes a refused field out of the model's requests; false when it is
// not one Silo can do without (or was dropped already).
func (c *chatgptClient) drop(model, param string) bool {
	param = strings.TrimSpace(param)
	for _, f := range chatgptDroppable {
		if param == f || strings.HasPrefix(param, f+".") || strings.HasPrefix(param, f+"[") {
			chatgptDropped.Lock()
			defer chatgptDropped.Unlock()
			m := chatgptDropped.m[model]
			if m == nil {
				m = map[string]bool{}
				chatgptDropped.m[model] = m
			}
			if m[f] {
				return false
			}
			m[f] = true
			return true
		}
	}
	return false
}

func chatgptIsDropped(model, field string) bool {
	chatgptDropped.Lock()
	defer chatgptDropped.Unlock()
	return chatgptDropped.m[model][field]
}

func (c *chatgptClient) post(ctx context.Context, path, token string, body any) (*http.Response, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Authorization", "Bearer "+token)
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "text/event-stream")
	res, err := chatgptStreamHTTP.Do(hr)
	if err != nil {
		return nil, chatgptNetErr(err)
	}
	return res, nil
}

// body is the Responses request for a neutral one.
func (c *chatgptClient) body(req Request) map[string]any {
	input := responsesInput(req.Model, RepairToolPairs(req.Messages))
	b := map[string]any{
		"model":  req.Model,
		"input":  input,
		"store":  false,
		"stream": true,
	}
	if sys := joinSystem(req.System); sys != "" {
		b["instructions"] = sys
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			params := json.RawMessage(t.Parameters)
			if len(params) == 0 {
				params = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			tools = append(tools, map[string]any{"type": "function", "name": t.Name, "description": t.Description, "parameters": params, "strict": false})
		}
		b["tools"] = tools
		b["tool_choice"] = "auto"
	}
	drop := func(f string) bool { return chatgptIsDropped(req.Model, f) }
	if !drop("include") {
		// With store false, a tool loop keeps the model's reasoning only by
		// handing it back encrypted.
		b["include"] = []string{"reasoning.encrypted_content"}
	}
	if !drop("reasoning") {
		reasoning := map[string]any{}
		if req.Thinking != "" {
			reasoning["effort"] = wireEffort(req.Thinking)
		}
		if !drop("reasoning.summary") {
			reasoning["summary"] = "auto"
		}
		if len(reasoning) > 0 {
			b["reasoning"] = reasoning
		}
	}
	if req.Cache.Enabled && req.Cache.Key != "" && !drop("prompt_cache_key") {
		b["prompt_cache_key"] = req.Cache.Key
	}
	return b
}

// responsesInput is the conversation as Responses input items. A turn's
// reasoning goes back before its calls, and only to the model that wrote it.
func responsesInput(model string, msgs []Message) []any {
	out := make([]any, 0, len(msgs))
	for _, m := range msgs {
		switch m.Role {
		case RoleUser:
			if len(m.Images) == 0 {
				out = append(out, map[string]any{"type": "message", "role": "user", "content": m.Text})
				continue
			}
			parts := []map[string]any{}
			if m.Text != "" {
				parts = append(parts, map[string]any{"type": "input_text", "text": m.Text})
			}
			for _, img := range m.Images {
				detail := img.Detail
				if detail == "" {
					detail = "auto"
				}
				parts = append(parts, map[string]any{"type": "input_image", "image_url": dataURL(img), "detail": detail})
			}
			out = append(out, map[string]any{"type": "message", "role": "user", "content": parts})
		case RoleAssistant:
			if m.ThinkingModel == model {
				for _, t := range m.Thinking {
					if t.Signature != "" && json.Valid([]byte(t.Signature)) {
						out = append(out, json.RawMessage(t.Signature))
					}
				}
			}
			if strings.TrimSpace(m.Text) != "" || len(m.ToolCalls) == 0 {
				out = append(out, map[string]any{"type": "message", "role": "assistant", "content": m.Text})
			}
			for _, tc := range m.ToolCalls {
				args := tc.Arguments
				if strings.TrimSpace(args) == "" {
					args = "{}"
				}
				out = append(out, map[string]any{"type": "function_call", "call_id": tc.ID, "name": tc.Name, "arguments": args})
			}
		case RoleTool:
			out = append(out, map[string]any{"type": "function_call_output", "call_id": m.ToolCallID, "output": m.Text})
		}
	}
	return out
}

func (c *chatgptClient) Complete(ctx context.Context, req Request) (Response, error) {
	st, err := c.Stream(ctx, req)
	if err != nil {
		return Response{}, err
	}
	defer st.Close()
	var res Response
	var text, think strings.Builder
	calls := map[int]*ToolCall{}
	var order []int
	for st.Next() {
		ev := st.Event()
		switch ev.Kind {
		case EventText:
			text.WriteString(ev.Text)
		case EventReasoning:
			think.WriteString(ev.Text)
		case EventToolCallStart:
			calls[ev.Index] = &ToolCall{ID: ev.ToolCallID, Name: ev.ToolName}
			order = append(order, ev.Index)
		case EventToolCallDelta:
			if tc := calls[ev.Index]; tc != nil {
				tc.Arguments += ev.Text
			}
		case EventUsage:
			res.Usage = ev.Usage
		}
	}
	if err := st.Err(); err != nil {
		return Response{}, err
	}
	res.Text, res.Reasoning = text.String(), think.String()
	for _, i := range order {
		res.ToolCalls = append(res.ToolCalls, *calls[i])
	}
	return res, nil
}

// chatgptAPIError is a refusal from the Responses route, worded for the
// operator from OpenAI's code: never the token, never a raw body.
type chatgptAPIError struct {
	Status  int
	Code    string
	Param   string
	Message string
	Request string
}

func (e *chatgptAPIError) Error() string {
	var msg string
	switch e.Code {
	case "subscription_sharing_usage_limit_exceeded":
		msg = "the ChatGPT plan's usage limit is reached, for the plan or for Silo's share of it: see chatgpt.com/settings/usage"
	case "subscription_sharing_user_not_eligible":
		msg = "ChatGPT plan use is not available for this account, workspace or region"
	case "subscription_sharing_usage_unavailable", "subscription_sharing_user_unavailable":
		msg = "OpenAI could not check the ChatGPT plan just now; try again shortly"
	case "subscription_sharing_unsupported_capability":
		msg = "this is not supported on a ChatGPT plan"
		if e.Param != "" {
			msg += " (" + e.Param + ")"
		}
	case "subscription_sharing_route_not_supported":
		msg = "OpenAI does not take this request on a ChatGPT plan"
	case "subscription_sharing_invalid_user", "chatpass_v2_scope_not_authorized", "chatpass_v2_invalid_authorization_context":
		msg = "OpenAI did not accept the ChatGPT sign-in for this (" + e.Code + "): an admin signs in again under Admin → Settings → Models → Providers"
	default:
		switch {
		case e.Message != "":
			msg = e.Message
		case e.Status == http.StatusUnauthorized:
			msg = "OpenAI did not accept the ChatGPT sign-in: an admin signs in again under Admin → Settings → Models → Providers"
		case e.Status != 0:
			msg = fmt.Sprintf("OpenAI answered http %d", e.Status)
		default:
			msg = "OpenAI ended the answer with an error"
		}
		if e.Code != "" {
			msg += " (" + e.Code + ")"
		}
	}
	if e.Request != "" {
		msg += "; request " + e.Request
	}
	return "ChatGPT plan: " + msg
}

func readChatGPTError(res *http.Response) *chatgptAPIError {
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	e := parseChatGPTError(body)
	e.Status = res.StatusCode
	e.Request = chatgptSafe(res.Header.Get("X-Request-Id"))
	return e
}

// parseChatGPTError reads either shape OpenAI answers in: the Responses
// error object, or the admission layer's {"detail": "..."}.
func parseChatGPTError(body []byte) *chatgptAPIError {
	var v struct {
		Error *struct {
			Code    string `json:"code"`
			Type    string `json:"type"`
			Param   string `json:"param"`
			Message string `json:"message"`
		} `json:"error"`
		Detail  any    `json:"detail"`
		Code    string `json:"code"`
		Param   string `json:"param"`
		Message string `json:"message"`
	}
	e := &chatgptAPIError{}
	if json.Unmarshal(body, &v) != nil {
		return e
	}
	switch {
	case v.Error != nil:
		e.Code, e.Param, e.Message = v.Error.Code, v.Error.Param, v.Error.Message
		if e.Code == "" {
			e.Code = v.Error.Type
		}
	case v.Code != "" || v.Message != "":
		e.Code, e.Param, e.Message = v.Code, v.Param, v.Message
	default:
		if s, ok := v.Detail.(string); ok {
			e.Message = s
		}
	}
	e.Code, e.Param = chatgptSafe(e.Code), chatgptSafe(e.Param)
	e.Message = clip(oneLine(e.Message), 300)
	return e
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// responsesStream reads the Responses event stream into neutral events.
type responsesStream struct {
	body  io.ReadCloser
	sc    *bufio.Scanner
	queue []Event
	done  bool
	err   error
	// completed is the terminal event; a stream that ends before it was cut.
	completed bool
	// args and texts are what was streamed per output item, so an item whose
	// whole content arrives only at its end is not lost or doubled.
	args   map[int]string
	texts  map[int]bool
	calls  map[int]bool
	summed map[int]int
}

func newResponsesStream(body io.ReadCloser) *responsesStream {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64<<10), 32<<20)
	return &responsesStream{body: body, sc: sc, args: map[int]string{}, texts: map[int]bool{}, calls: map[int]bool{}, summed: map[int]int{}}
}

func (s *responsesStream) Next() bool {
	for len(s.queue) == 0 {
		if s.done {
			return false
		}
		data, ok := s.read()
		if !ok {
			s.done = true
			switch {
			case s.err != nil:
			case !s.completed:
				s.err = errors.New("ChatGPT plan: the answer was cut off before it finished")
			default:
				s.queue = append(s.queue, Event{Kind: EventDone})
			}
			break
		}
		if err := s.handle(data); err != nil {
			s.err, s.done = err, true
			break
		}
		if s.completed {
			s.done = true
			s.queue = append(s.queue, Event{Kind: EventDone})
		}
	}
	return len(s.queue) > 0
}

// read returns the data of the next server-sent event.
func (s *responsesStream) read() ([]byte, bool) {
	var data []byte
	for s.sc.Scan() {
		line := s.sc.Bytes()
		if len(line) == 0 {
			if len(data) > 0 {
				return data, true
			}
			continue
		}
		if v, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if len(data) > 0 {
				data = append(data, '\n')
			}
			data = append(data, bytes.TrimPrefix(v, []byte(" "))...)
		}
	}
	if err := s.sc.Err(); err != nil {
		s.err = fmt.Errorf("ChatGPT plan: the answer stopped: %w", err)
		return nil, false
	}
	if len(data) > 0 {
		return data, true
	}
	return nil, false
}

type responsesItem struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Content   []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Summary []struct {
		Text string `json:"text"`
	} `json:"summary"`
}

type responsesEvent struct {
	Type         string          `json:"type"`
	Delta        string          `json:"delta"`
	OutputIndex  int             `json:"output_index"`
	SummaryIndex int             `json:"summary_index"`
	Item         json.RawMessage `json:"item"`
	Response     *struct {
		Status string `json:"status"`
		Error  *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		IncompleteDetails *struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
		Usage *struct {
			InputTokens        int `json:"input_tokens"`
			OutputTokens       int `json:"output_tokens"`
			InputTokensDetails struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"input_tokens_details"`
		} `json:"usage"`
	} `json:"response"`
	Code    string `json:"code"`
	Param   string `json:"param"`
	Message string `json:"message"`
}

func (s *responsesStream) handle(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) {
		return nil
	}
	var ev responsesEvent
	if json.Unmarshal(data, &ev) != nil {
		return nil
	}
	i := ev.OutputIndex
	switch ev.Type {
	case "response.output_text.delta":
		if ev.Delta != "" {
			s.texts[i] = true
			s.queue = append(s.queue, Event{Kind: EventText, Text: ev.Delta})
		}
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		if ev.Delta != "" {
			s.queue = append(s.queue, Event{Kind: EventReasoning, Text: ev.Delta})
		}
	case "response.reasoning_summary_part.added":
		if s.summed[i] > 0 {
			s.queue = append(s.queue, Event{Kind: EventReasoning, Text: "\n\n"})
		}
		s.summed[i]++
	case "response.output_item.added":
		var it responsesItem
		if json.Unmarshal(ev.Item, &it) == nil && it.Type == "function_call" {
			s.start(i, it)
		}
	case "response.function_call_arguments.delta":
		if ev.Delta != "" {
			s.args[i] += ev.Delta
			s.queue = append(s.queue, Event{Kind: EventToolCallDelta, Index: i, Text: ev.Delta})
		}
	case "response.output_item.done":
		var it responsesItem
		if json.Unmarshal(ev.Item, &it) != nil {
			return nil
		}
		switch it.Type {
		case "function_call":
			s.start(i, it)
			if rest, ok := strings.CutPrefix(it.Arguments, s.args[i]); ok && rest != "" {
				s.args[i] = it.Arguments
				s.queue = append(s.queue, Event{Kind: EventToolCallDelta, Index: i, Text: rest})
			}
		case "message":
			if !s.texts[i] {
				for _, part := range it.Content {
					if part.Text != "" && (part.Type == "output_text" || part.Type == "") {
						s.texts[i] = true
						s.queue = append(s.queue, Event{Kind: EventText, Text: part.Text})
					}
				}
			}
		case "reasoning":
			if keep := reasoningReplay(ev.Item); keep != "" {
				var sum []string
				for _, p := range it.Summary {
					sum = append(sum, p.Text)
				}
				s.queue = append(s.queue, Event{Kind: EventThinkingBlock, Block: &ThinkingBlock{Text: strings.Join(sum, "\n\n"), Signature: keep}})
			}
		}
	case "response.completed":
		if r := ev.Response; r != nil && r.Usage != nil {
			s.queue = append(s.queue, Event{Kind: EventUsage, Usage: Usage{
				InputTokens:     r.Usage.InputTokens,
				OutputTokens:    r.Usage.OutputTokens,
				CacheReadTokens: r.Usage.InputTokensDetails.CachedTokens,
			}})
		}
		s.completed = true
	case "response.failed":
		e := &chatgptAPIError{}
		if r := ev.Response; r != nil && r.Error != nil {
			e.Code, e.Message = chatgptSafe(r.Error.Code), clip(oneLine(r.Error.Message), 300)
		}
		return e
	case "response.incomplete":
		reason := "it stopped early"
		if r := ev.Response; r != nil && r.IncompleteDetails != nil && r.IncompleteDetails.Reason != "" {
			reason = "it stopped early: " + chatgptSafe(r.IncompleteDetails.Reason)
		}
		return errors.New("ChatGPT plan: the answer is incomplete, " + reason)
	case "error":
		return &chatgptAPIError{Code: chatgptSafe(ev.Code), Param: chatgptSafe(ev.Param), Message: clip(oneLine(ev.Message), 300)}
	}
	return nil
}

// reasoningReplay is a reasoning item as it is handed back on the next
// request: its id, summary and encrypted content. With store false an item
// without its encrypted content refers to nothing OpenAI kept, so it is not
// handed back at all ("").
func reasoningReplay(raw json.RawMessage) string {
	var it struct {
		ID        string          `json:"id"`
		Summary   json.RawMessage `json:"summary"`
		Encrypted string          `json:"encrypted_content"`
	}
	if json.Unmarshal(raw, &it) != nil || it.Encrypted == "" {
		return ""
	}
	if len(it.Summary) == 0 || string(it.Summary) == "null" {
		it.Summary = json.RawMessage("[]")
	}
	out, err := json.Marshal(map[string]any{"type": "reasoning", "id": it.ID, "summary": it.Summary, "encrypted_content": it.Encrypted})
	if err != nil {
		return ""
	}
	return string(out)
}

// start opens a tool call once, at its first sight.
func (s *responsesStream) start(i int, it responsesItem) {
	if s.calls[i] {
		return
	}
	s.calls[i] = true
	s.queue = append(s.queue, Event{Kind: EventToolCallStart, Index: i, ToolCallID: it.CallID, ToolName: it.Name})
}

func (s *responsesStream) Event() Event {
	if len(s.queue) == 0 {
		return Event{}
	}
	e := s.queue[0]
	s.queue = s.queue[1:]
	return e
}

func (s *responsesStream) Err() error   { return s.err }
func (s *responsesStream) Close() error { return s.body.Close() }

// chatgptModel is one entry of the account's model catalog.
type chatgptModel struct {
	Slug          string `json:"slug"`
	ID            string `json:"id"`
	DisplayName   string `json:"display_name"`
	Visibility    string `json:"visibility"`
	ContextWindow int    `json:"context_window"`
	Reasoning     []struct {
		Effort string `json:"effort"`
	} `json:"supported_reasoning_levels"`
}

type chatgptCatalog struct {
	at     time.Time
	models []chatgptModel
}

var chatgptCatalogs = struct {
	sync.Mutex
	m map[*chatgptStore]chatgptCatalog
}{m: map[*chatgptStore]chatgptCatalog{}}

// chatgptForgetModels drops a store's catalog: it is the account's.
func chatgptForgetModels(s *chatgptStore) {
	chatgptCatalogs.Lock()
	delete(chatgptCatalogs.m, s)
	chatgptCatalogs.Unlock()
}

// catalog is the signed-in account's models that are meant to be shown, in
// OpenAI's order, kept for 10 minutes.
func (c *chatgptClient) catalog(ctx context.Context) ([]chatgptModel, error) {
	chatgptCatalogs.Lock()
	cat, ok := chatgptCatalogs.m[c.store]
	chatgptCatalogs.Unlock()
	if ok && time.Since(cat.at) < 10*time.Minute {
		return cat.models, nil
	}
	token, err := c.store.token(ctx, "")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	hr, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/models", nil)
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Authorization", "Bearer "+token)
	res, err := chatgptStreamHTTP.Do(hr)
	if err != nil {
		return nil, chatgptNetErr(err)
	}
	if res.StatusCode != http.StatusOK {
		return nil, readChatGPTError(res)
	}
	defer res.Body.Close()
	var body struct {
		Models []chatgptModel `json:"models"`
		Data   []chatgptModel `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}
	var out []chatgptModel
	for _, m := range append(body.Models, body.Data...) {
		if m.Slug == "" {
			m.Slug = m.ID
		}
		if m.Slug != "" && (m.Visibility == "" || m.Visibility == "list") {
			out = append(out, m)
		}
	}
	chatgptCatalogs.Lock()
	chatgptCatalogs.m[c.store] = chatgptCatalog{at: time.Now(), models: out}
	chatgptCatalogs.Unlock()
	return out, nil
}

// ListModels is the account's catalog. It is what OpenAI shows the account,
// not a promise each model takes every request.
func (c *chatgptClient) ListModels(ctx context.Context) ([]ModelInfo, error) {
	cat, err := c.catalog(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ModelInfo, 0, len(cat))
	for _, m := range cat {
		out = append(out, ModelInfo{ID: m.Slug, Name: m.DisplayName, ContextWindow: m.ContextWindow, Kind: KindText})
	}
	return out, nil
}

func (c *chatgptClient) find(ctx context.Context, model string) (chatgptModel, bool, error) {
	cat, err := c.catalog(ctx)
	if err != nil {
		return chatgptModel{}, false, err
	}
	for _, m := range cat {
		if m.Slug == model {
			return m, true, nil
		}
	}
	return chatgptModel{}, false, nil
}

// chatgptThinking is what a plan model takes when its catalog entry does not
// say: every model on the plan reasons.
var chatgptThinking = []string{ThinkingLow, ThinkingMedium, ThinkingHigh}

// ThinkingLevels reads the catalog's reasoning levels, else the plan's
// common ones.
func (c *chatgptClient) ThinkingLevels(ctx context.Context, model string) ([]string, error) {
	m, ok, err := c.find(ctx, model)
	if err != nil || !ok || len(m.Reasoning) == 0 {
		return chatgptThinking, nil
	}
	var out []string
	for _, l := range ThinkingOrder {
		for _, r := range m.Reasoning {
			if r.Effort == wireEffort(l) || r.Effort == l {
				out = append(out, l)
				break
			}
		}
	}
	if len(out) == 0 {
		return chatgptThinking, nil
	}
	return out, nil
}

// ContextWindow is the catalog's, where it gives one.
func (c *chatgptClient) ContextWindow(ctx context.Context, model string) (int, error) {
	m, ok, err := c.find(ctx, model)
	if err != nil {
		return 0, err
	}
	if !ok || m.ContextWindow <= 0 {
		return 0, errNoWindow
	}
	return m.ContextWindow, nil
}
