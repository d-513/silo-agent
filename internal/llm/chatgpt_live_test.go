//go:build live

package llm

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveChatGPT runs the real route on a signed-in directory: the model
// catalog, a turn that calls a tool, and the turn after its result with the
// reasoning handed back. Sign in once in Admin, then
//
//	SILO_CHATGPT_DIR=data/chatgpt go test -tags live ./internal/llm -run TestLiveChatGPT -v
//
// SILO_CHATGPT_MODEL picks the model (default: the catalog's first). It
// spends the plan; run it by hand after touching the request or the stream.
func TestLiveChatGPT(t *testing.T) {
	dir := os.Getenv("SILO_CHATGPT_DIR")
	if dir == "" {
		t.Skip("SILO_CHATGPT_DIR names a signed-in directory")
	}
	c, err := New(ChatGPT, Settings{"dir": dir})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	models, err := c.(ModelLister).ListModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) == 0 {
		t.Fatal("the account lists no models")
	}
	model := os.Getenv("SILO_CHATGPT_MODEL")
	if model == "" {
		model = models[0].ID
	}
	t.Logf("%d models; using %s", len(models), model)
	req := Request{
		Model:    model,
		System:   []SystemBlock{{Text: "You are a test. Use the tool when asked; answer in one short sentence."}},
		Messages: []Message{{Role: RoleUser, Text: "What is the weather in Warsaw? Use the weather tool."}},
		Tools: []Tool{{Name: "weather", Description: "The weather in a city.", Parameters: json.RawMessage(
			`{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}`)}},
		Thinking: ThinkingLow,
		Cache:    CachePolicy{Enabled: true, Key: "silo-live-test"},
	}
	st, err := c.Stream(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	var calls []ToolCall
	var blocks []ThinkingBlock
	var text strings.Builder
	for st.Next() {
		ev := st.Event()
		switch ev.Kind {
		case EventToolCallStart:
			calls = append(calls, ToolCall{ID: ev.ToolCallID, Name: ev.ToolName})
		case EventToolCallDelta:
			calls[len(calls)-1].Arguments += ev.Text
		case EventThinkingBlock:
			blocks = append(blocks, *ev.Block)
		case EventText:
			text.WriteString(ev.Text)
		case EventUsage:
			t.Logf("usage %+v", ev.Usage)
		}
	}
	st.Close()
	if err := st.Err(); err != nil {
		t.Fatal(err)
	}
	if len(calls) == 0 || calls[0].Name != "weather" || !strings.Contains(strings.ToLower(calls[0].Arguments), "warsaw") {
		t.Fatalf("no weather call: %+v (said %q)", calls, text.String())
	}
	req.Messages = append(req.Messages,
		Message{Role: RoleAssistant, Text: text.String(), ToolCalls: calls[:1], Thinking: blocks, ThinkingModel: model},
		Message{Role: RoleTool, ToolCallID: calls[0].ID, Text: "Sunny, 21 °C."})
	res, err := c.Complete(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, "21") {
		t.Errorf("the answer does not use the result: %q", res.Text)
	}
	t.Logf("answer %q, %d reasoning items handed back", res.Text, len(blocks))
}
