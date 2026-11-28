package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/apptest"
)

// The ChatGPT plan is a sign-in provider in Admin like Claude Agent: it says
// whose plan pays and answers who is signed in from its own folder under
// the data directory, without asking OpenAI. The sign-in itself, the
// requests and the refreshes are pinned against a fake OpenAI in
// internal/llm (chatgpt_test.go).
func TestChatGPTProviderAccount(t *testing.T) {
	data := t.TempDir()
	h := apptest.New(t, apptest.WithDataDir(data))
	ctx := h.Ctx()

	settings, err := h.Client.GetSettings(ctx, connect.NewRequest(&v1.GetSettingsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	var p *v1.Provider
	for _, x := range settings.Msg.GetProviders() {
		if x.GetId() == "chatgpt" {
			p = x
		}
	}
	if p == nil || !p.GetSignIn() || p.GetSignedIn() || !strings.Contains(p.GetWarning(), "open-source and locally hosted") || len(p.GetKinds()) != 1 || p.GetKinds()[0] != "text" {
		t.Fatalf("provider %+v", p)
	}

	acc, err := h.Client.GetProviderAccount(ctx, connect.NewRequest(&v1.GetProviderAccountRequest{Provider: "chatgpt"}))
	if err != nil || acc.Msg.GetSignedIn() || acc.Msg.GetProblem() != "" || len(acc.Msg.GetMethods()) != 1 || acc.Msg.GetMethods()[0].GetLabel() != "Continue with ChatGPT" {
		t.Fatalf("fresh account: %+v %v", acc, err)
	}
	// A sign-in that ended says so, from the record in the data directory,
	// read again when it changes there.
	dir := filepath.Join(data, "chatgpt")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	rec := `{"ext_agent_host_id":"urn:uuid:1","client_id":"oaiapp_x","email":"ada@example.com","problem":"The ChatGPT sign-in has ended (refresh_token_expired): sign in again."}`
	if err := os.WriteFile(filepath.Join(dir, "credentials.json"), []byte(rec), 0o600); err != nil {
		t.Fatal(err)
	}
	acc, err = h.Client.GetProviderAccount(ctx, connect.NewRequest(&v1.GetProviderAccountRequest{Provider: "chatgpt"}))
	if err != nil || acc.Msg.GetSignedIn() || !strings.Contains(acc.Msg.GetProblem(), "sign in again") || len(acc.Msg.GetMethods()) != 2 {
		t.Fatalf("ended account: %+v %v", acc, err)
	}
	// Signing out with nothing to end changes nothing and is no error.
	if _, err := h.Client.SignOutProvider(ctx, connect.NewRequest(&v1.SignOutProviderRequest{Provider: "chatgpt"})); err != nil {
		t.Fatal(err)
	}
}
