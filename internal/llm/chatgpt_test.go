package llm

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeOpenAI is OpenAI's sign-in and Responses API as Sign in with ChatGPT
// documents them: discovery, keys, the token and revocation endpoints, the
// model catalog and a scripted Responses stream.
type fakeOpenAI struct {
	t   *testing.T
	srv *httptest.Server
	key *rsa.PrivateKey

	mu sync.Mutex
	// codes are issued authorization codes: what the exchange must match.
	codes map[string]fakeCode
	// access and refresh are the tokens in force; a used refresh token
	// leaves the map (rotation).
	access  map[string]bool
	refresh map[string]bool
	n       int
	// accessLife is expires_in for each answer, first the exchange.
	accessLife []int
	refreshes  int
	refuse     string // the refresh error to answer with
	revoked    []url.Values
	// reject401 is an access token answered 401 once.
	reject401 string
	// requests are the Responses request bodies, and script what each
	// answers: a status and body, or SSE events.
	requests []map[string]any
	script   []fakeAnswer
	scope    string
}

type fakeCode struct {
	client, challenge, nonce, subject, email string
}

type fakeAnswer struct {
	status int
	body   string
	events []string
}

func newFakeOpenAI(t *testing.T) *fakeOpenAI {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeOpenAI{t: t, key: key, codes: map[string]fakeCode{}, access: map[string]bool{}, refresh: map[string]bool{}, scope: chatgptScopes}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		u := f.srv.URL
		fakeJSON(w, 200, map[string]any{
			"issuer": u, "authorization_endpoint": u + "/api/accounts/authorize", "token_endpoint": u + "/api/accounts/oauth/token",
			"revocation_endpoint": u + "/api/accounts/oauth/revoke", "jwks_uri": u + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		pub := f.key.PublicKey
		fakeJSON(w, 200, map[string]any{"keys": []map[string]any{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
			"n": base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("/api/accounts/oauth/token", f.token)
	mux.HandleFunc("/api/accounts/oauth/revoke", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		f.revoked = append(f.revoked, r.PostForm)
		delete(f.refresh, r.PostForm.Get("token"))
		f.mu.Unlock()
		w.WriteHeader(200)
	})
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			fakeJSON(w, 401, map[string]any{"detail": "no"})
			return
		}
		fakeJSON(w, 200, map[string]any{"models": []map[string]any{
			{"slug": "gpt-test-sol", "display_name": "GPT Test Sol", "visibility": "list", "supported_reasoning_levels": []map[string]string{{"effort": "low"}, {"effort": "high"}, {"effort": "xhigh"}}},
			{"slug": "gpt-hidden", "display_name": "Hidden", "visibility": "hide"},
			{"slug": "gpt-test-luna", "display_name": "GPT Test Luna", "visibility": "list"},
		}})
	})
	mux.HandleFunc("/v1/responses", f.responses)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func fakeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeOpenAI) sign(claims map[string]any) string {
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	body := enc(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"}) + "." + enc(claims)
	sum := sha256.Sum256([]byte(body))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, sum[:])
	return body + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// tokens issues a new token pair. Called with mu held.
func (f *fakeOpenAI) tokens() (string, string, int) {
	f.n++
	a, r := fmt.Sprintf("at-%d", f.n), fmt.Sprintf("rt-%d", f.n)
	f.access[a], f.refresh[r] = true, true
	life := 3600
	if len(f.accessLife) > 0 {
		life, f.accessLife = f.accessLife[0], f.accessLife[1:]
	}
	return a, r, life
}

func (f *fakeOpenAI) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	q := r.PostForm
	f.mu.Lock()
	defer f.mu.Unlock()
	if q.Get("resource") != chatgptResource {
		fakeJSON(w, 400, map[string]any{"error": "invalid_target"})
		return
	}
	switch q.Get("grant_type") {
	case "authorization_code":
		c, ok := f.codes[q.Get("code")]
		delete(f.codes, q.Get("code"))
		sum := sha256.Sum256([]byte(q.Get("code_verifier")))
		if !ok || q.Get("client_id") != c.client || base64.RawURLEncoding.EncodeToString(sum[:]) != c.challenge || q.Get("redirect_uri") != chatgptRedirect {
			fakeJSON(w, 400, map[string]any{"error": "invalid_grant"})
			return
		}
		a, rt, life := f.tokens()
		id := f.sign(map[string]any{"iss": f.srv.URL, "aud": c.client, "sub": c.subject, "email": c.email, "nonce": c.nonce, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()})
		fakeJSON(w, 200, map[string]any{"access_token": a, "refresh_token": rt, "id_token": id, "token_type": "Bearer", "expires_in": life, "scope": f.scope})
	case "refresh_token":
		f.refreshes++
		if f.refuse != "" {
			fakeJSON(w, 400, map[string]any{"error": f.refuse, "error_description": "secret rt-1 mentioned"})
			return
		}
		if !f.refresh[q.Get("refresh_token")] || !strings.HasPrefix(q.Get("client_id"), "oaiapp_") {
			fakeJSON(w, 400, map[string]any{"error": "refresh_token_reused"})
			return
		}
		delete(f.refresh, q.Get("refresh_token"))
		a, rt, life := f.tokens()
		fakeJSON(w, 200, map[string]any{"access_token": a, "refresh_token": rt, "token_type": "Bearer", "expires_in": life, "scope": f.scope})
	default:
		fakeJSON(w, 400, map[string]any{"error": "unsupported_grant_type"})
	}
}

func (f *fakeOpenAI) authorized(r *http.Request) bool {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	f.mu.Lock()
	defer f.mu.Unlock()
	if tok == f.reject401 {
		f.reject401 = ""
		return false
	}
	return f.access[tok]
}

func (f *fakeOpenAI) responses(w http.ResponseWriter, r *http.Request) {
	if !f.authorized(r) {
		fakeJSON(w, 401, map[string]any{"detail": "Unauthorized"})
		return
	}
	var body map[string]any
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &body)
	f.mu.Lock()
	f.requests = append(f.requests, body)
	var a fakeAnswer
	if len(f.script) > 0 {
		a, f.script = f.script[0], f.script[1:]
	} else {
		a = fakeAnswer{events: textAnswer("ok")}
	}
	f.mu.Unlock()
	if a.status != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(a.status)
		_, _ = io.WriteString(w, a.body)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, ev := range a.events {
		_, _ = fmt.Fprintf(w, "event: x\ndata: %s\n\n", ev)
	}
}

func textAnswer(text string) []string {
	return []string{
		`{"type":"response.created"}`,
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"message"}}`,
		fmt.Sprintf(`{"type":"response.output_text.delta","output_index":0,"delta":%q}`, text),
		`{"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":12,"output_tokens":3,"input_tokens_details":{"cached_tokens":8}}}}`,
	}
}

// browse plays the browser: OpenAI's page signs who in and redirects to the
// loopback address, which is what the operator pastes.
func (f *fakeOpenAI) browse(t *testing.T, page, subject, email string) string {
	t.Helper()
	u, err := url.Parse(page)
	if err != nil || !strings.HasPrefix(page, f.srv.URL+"/api/accounts/authorize?") {
		t.Fatalf("sign-in page %q", page)
	}
	q := u.Query()
	client := q.Get("client_id")
	if client == chatgptDynamic {
		client = "oaiapp_" + subject
	}
	code := "code-" + subject + "-" + q.Get("state")[:6]
	f.mu.Lock()
	f.codes[code] = fakeCode{client: client, challenge: q.Get("code_challenge"), nonce: q.Get("nonce"), subject: subject, email: email}
	f.mu.Unlock()
	back := url.Values{"code": {code}, "state": {q.Get("state")}, "scope": {strings.ReplaceAll(f.scope, " ", "+")}}
	if q.Get("client_id") == chatgptDynamic {
		back.Set("client_id", client)
	}
	return q.Get("redirect_uri") + "?" + back.Encode()
}

func newChatGPTTest(t *testing.T) (*fakeOpenAI, *chatgptClient, string) {
	f := newFakeOpenAI(t)
	dir := t.TempDir()
	c, err := New(ChatGPT, Settings{"dir": dir, "issuer": f.srv.URL, "base_url": f.srv.URL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	return f, c.(*chatgptClient), dir
}

// signIn runs a first sign-in through to the end.
func signIn(t *testing.T, f *fakeOpenAI, c *chatgptClient) {
	t.Helper()
	ctx := context.Background()
	step, err := c.BeginSignIn(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.FinishSignIn(ctx, f.browse(t, step.URL, "user-1", "ada@example.com")); err != nil {
		t.Fatal(err)
	}
}

func TestChatGPTSignIn(t *testing.T) {
	f, c, dir := newChatGPTTest(t)
	ctx := context.Background()
	if got := c.SignInMethods(); len(got) != 1 || got[0].ID != chatgptMethodNew {
		t.Fatalf("methods before any sign-in: %+v", got)
	}
	step, err := c.BeginSignIn(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if step.Paste != PasteAddress {
		t.Errorf("paste = %q", step.Paste)
	}
	u, _ := url.Parse(step.URL)
	q := u.Query()
	for k, want := range map[string]string{
		"client_id": chatgptDynamic, "agent_name_hint": "Silo", "response_type": "code", "redirect_uri": "http://127.0.0.1:1455/auth/callback",
		"scope": "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct", "resource": "https://api.openai.com/v1", "code_challenge_method": "S256",
	} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	host := q.Get("ext_agent_host_id")
	if !strings.HasPrefix(host, "urn:uuid:") || q.Get("state") == "" || q.Get("nonce") == "" || q.Get("code_challenge") == "" {
		t.Errorf("page %s", step.URL)
	}

	back := f.browse(t, step.URL, "user-1", "ada@example.com")
	// What is not the address is refused and keeps the sign-in waiting.
	for _, bad := range []string{"", "hello", "http://127.0.0.1:1455/auth/callback?code=x&state=other"} {
		if _, err := c.FinishSignIn(ctx, bad); err == nil {
			t.Errorf("finish %q: no error", bad)
		}
	}
	step2, _ := c.BeginSignIn(ctx, "")
	back = f.browse(t, step2.URL, "user-1", "ada@example.com")
	if _, err := c.FinishSignIn(ctx, "  "+back+"\n"); err != nil {
		t.Fatal(err)
	}
	st, _ := c.AccountStatus(ctx)
	if !st.SignedIn || st.Email != "ada@example.com" || st.Problem != "" {
		t.Errorf("status %+v", st)
	}
	info, err := os.Stat(filepath.Join(dir, "credentials.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("credentials file: %v %v", info, err)
	}
	var rec chatgptRecord
	raw, _ := os.ReadFile(filepath.Join(dir, "credentials.json"))
	_ = json.Unmarshal(raw, &rec)
	if rec.ClientID != "oaiapp_user-1" || rec.HostID != host || rec.Subject != "user-1" || rec.RefreshToken == "" {
		t.Errorf("record %+v", rec)
	}

	// Signing in again reuses the registration: its client id, hints, no
	// agent name, the same host.
	if got := c.SignInMethods(); len(got) != 2 || got[0].ID != chatgptMethodSaved {
		t.Fatalf("methods after a sign-in: %+v", got)
	}
	step, _ = c.BeginSignIn(ctx, chatgptMethodSaved)
	q = mustQuery(t, step.URL)
	if q.Get("client_id") != "oaiapp_user-1" || q.Get("agent_name_hint") != "" || q.Get("login_hint") != "ada@example.com" || q.Get("id_token_hint") == "" || q.Get("ext_agent_host_id") != host {
		t.Errorf("returning page %s", step.URL)
	}
	// Another account on the saved registration is refused.
	if _, err := c.FinishSignIn(ctx, f.browse(t, step.URL, "user-2", "bob@example.com")); err == nil || !strings.Contains(err.Error(), "different ChatGPT account") {
		t.Errorf("another account: %v", err)
	}
	// Use another account registers anew and replaces it.
	step, _ = c.BeginSignIn(ctx, chatgptMethodNew)
	if _, err := c.FinishSignIn(ctx, f.browse(t, step.URL, "user-2", "bob@example.com")); err != nil {
		t.Fatal(err)
	}
	if st, _ := c.AccountStatus(ctx); st.Email != "bob@example.com" {
		t.Errorf("after switching: %+v", st)
	}

	// Sign out revokes the refresh token and keeps the registration.
	if _, err := c.SignOut(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.revoked) != 1 || f.revoked[0].Get("client_id") != "oaiapp_user-2" || f.revoked[0].Get("token_type_hint") != "refresh_token" || f.revoked[0].Get("token") == "" {
		t.Errorf("revoked %v", f.revoked)
	}
	st, _ = c.AccountStatus(ctx)
	if st.SignedIn || st.Problem != "" {
		t.Errorf("after sign-out: %+v", st)
	}
	if _, err := c.Stream(ctx, Request{Model: "m"}); err == nil || !strings.Contains(err.Error(), "nobody is signed in") {
		t.Errorf("stream signed out: %v", err)
	}
	step, _ = c.BeginSignIn(ctx, "")
	if q := mustQuery(t, step.URL); q.Get("client_id") != "oaiapp_user-2" || q.Get("id_token_hint") != "" || q.Get("ext_agent_host_id") != host {
		t.Errorf("after sign-out the page is %s", step.URL)
	}
}

func mustQuery(t *testing.T, page string) url.Values {
	t.Helper()
	u, err := url.Parse(page)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

func TestChatGPTDeclinedAndNoPlan(t *testing.T) {
	f, c, _ := newChatGPTTest(t)
	ctx := context.Background()
	step, _ := c.BeginSignIn(ctx, "")
	state := mustQuery(t, step.URL).Get("state")
	if _, err := c.FinishSignIn(ctx, chatgptRedirect+"?error=access_denied&state="+state); err == nil || !strings.Contains(err.Error(), "declined") {
		t.Errorf("declined: %v", err)
	}
	// A sign-in without the plan scope is kept but says so, and asks nothing.
	f.scope = "openid profile email offline_access"
	step, _ = c.BeginSignIn(ctx, "")
	if _, err := c.FinishSignIn(ctx, f.browse(t, step.URL, "user-1", "ada@example.com")); err == nil || !strings.Contains(err.Error(), "did not allow") {
		t.Errorf("no plan scope: %v", err)
	}
	if st, _ := c.AccountStatus(ctx); !st.SignedIn || !strings.Contains(st.Problem, "did not allow") {
		t.Errorf("status %+v", st)
	}
	if _, err := c.Stream(ctx, Request{Model: "m"}); err == nil {
		t.Error("streamed without the plan scope")
	}
	if len(f.requests) != 0 {
		t.Errorf("asked the API %d times", len(f.requests))
	}
}

func collectStream(t *testing.T, st Stream) ([]Event, error) {
	t.Helper()
	defer st.Close()
	var out []Event
	for st.Next() {
		out = append(out, st.Event())
	}
	return out, st.Err()
}

func TestChatGPTResponses(t *testing.T) {
	f, c, _ := newChatGPTTest(t)
	signIn(t, f, c)
	ctx := context.Background()
	enc := `{"type":"reasoning","id":"rs_1","status":"completed","summary":[{"type":"summary_text","text":"Look first."}],"encrypted_content":"ENC"}`
	f.script = []fakeAnswer{{events: []string{
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning"}}`,
		`{"type":"response.reasoning_summary_part.added","output_index":0,"summary_index":0}`,
		`{"type":"response.reasoning_summary_text.delta","output_index":0,"delta":"Look first."}`,
		`{"type":"response.output_item.done","output_index":0,"item":` + enc + `}`,
		`{"type":"response.output_item.added","output_index":1,"item":{"type":"message"}}`,
		`{"type":"response.output_text.delta","output_index":1,"delta":"Reading "}`,
		`{"type":"response.output_text.delta","output_index":1,"delta":"it."}`,
		`{"type":"response.output_item.done","output_index":1,"item":{"type":"message","content":[{"type":"output_text","text":"Reading it."}]}}`,
		`{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","call_id":"call_a","name":"read","arguments":""}}`,
		`{"type":"response.function_call_arguments.delta","output_index":2,"delta":"{\"path\":"}`,
		`{"type":"response.function_call_arguments.delta","output_index":2,"delta":"\"a.txt\"}"}`,
		`{"type":"response.output_item.done","output_index":2,"item":{"type":"function_call","call_id":"call_a","name":"read","arguments":"{\"path\":\"a.txt\"}"}}`,
		// A call whose arguments come only at its end.
		`{"type":"response.output_item.done","output_index":3,"item":{"type":"function_call","call_id":"call_b","name":"grep","arguments":"{\"q\":\"x\"}"}}`,
		`{"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":100,"output_tokens":20,"input_tokens_details":{"cached_tokens":64}}}}`,
	}}}
	req := Request{
		Model:    "gpt-test-sol",
		System:   []SystemBlock{{Text: "You are a Bot. ", CacheAfter: true}, {Text: "Be brief."}},
		Messages: []Message{{Role: RoleUser, Text: "Read a.txt", Images: []Image{{Mime: "image/png", Data: []byte{1, 2}}}}},
		Tools:    []Tool{{Name: "read", Description: "Read a file", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)}, {Name: "grep"}},
		Cache:    CachePolicy{Enabled: true, Key: "silo-bot-1"},
		Thinking: ThinkingHigh, MaxTokens: 999,
	}
	st, err := c.Stream(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	evs, err := collectStream(t, st)
	if err != nil {
		t.Fatal(err)
	}
	var text, think strings.Builder
	args := map[int]string{}
	var starts []Event
	var block *ThinkingBlock
	var usage Usage
	for _, e := range evs {
		switch e.Kind {
		case EventText:
			text.WriteString(e.Text)
		case EventReasoning:
			think.WriteString(e.Text)
		case EventToolCallStart:
			starts = append(starts, e)
		case EventToolCallDelta:
			args[e.Index] += e.Text
		case EventThinkingBlock:
			block = e.Block
		case EventUsage:
			usage = e.Usage
		}
	}
	if text.String() != "Reading it." || think.String() != "Look first." {
		t.Errorf("text %q think %q", text.String(), think.String())
	}
	if len(starts) != 2 || starts[0].ToolCallID != "call_a" || starts[0].ToolName != "read" || starts[1].ToolName != "grep" {
		t.Errorf("starts %+v", starts)
	}
	if args[2] != `{"path":"a.txt"}` || args[3] != `{"q":"x"}` {
		t.Errorf("args %v", args)
	}
	if usage != (Usage{InputTokens: 100, OutputTokens: 20, CacheReadTokens: 64}) {
		t.Errorf("usage %+v", usage)
	}
	if evs[len(evs)-1].Kind != EventDone {
		t.Errorf("last event %v", evs[len(evs)-1].Kind)
	}
	if block == nil || block.Text != "Look first." || strings.Contains(block.Signature, "status") || !strings.Contains(block.Signature, `"encrypted_content":"ENC"`) {
		t.Fatalf("block %+v", block)
	}

	body := f.requests[0]
	if body["store"] != false || body["stream"] != true || body["instructions"] != "You are a Bot. Be brief." || body["prompt_cache_key"] != "silo-bot-1" || body["model"] != "gpt-test-sol" {
		t.Errorf("body %v", body)
	}
	for _, forbidden := range []string{"max_output_tokens", "temperature", "top_p", "previous_response_id", "metadata", "user", "prompt_cache_retention"} {
		if _, ok := body[forbidden]; ok {
			t.Errorf("sent %s", forbidden)
		}
	}
	if r, _ := body["reasoning"].(map[string]any); r["effort"] != "high" || r["summary"] != "auto" {
		t.Errorf("reasoning %v", body["reasoning"])
	}
	input := body["input"].([]any)
	if first := input[0].(map[string]any); first["role"] != "user" || len(first["content"].([]any)) != 2 {
		t.Errorf("first item %v", first)
	}
	for _, it := range input {
		if it.(map[string]any)["role"] == "system" {
			t.Error("a system message in input")
		}
	}

	// The tool loop goes on: the reasoning goes back before the calls, to
	// the model that wrote it only.
	asst := Message{Role: RoleAssistant, Text: "Reading it.", ToolCalls: []ToolCall{{ID: "call_a", Name: "read", Arguments: `{"path":"a.txt"}`}}, Thinking: []ThinkingBlock{*block}, ThinkingModel: "gpt-test-sol"}
	req.Messages = append(req.Messages, asst, Message{Role: RoleTool, ToolCallID: "call_a", Text: "hello"})
	if _, err := c.Complete(ctx, req); err != nil {
		t.Fatal(err)
	}
	kinds := func(body map[string]any) []string {
		var out []string
		for _, it := range body["input"].([]any) {
			m := it.(map[string]any)
			out = append(out, fmt.Sprint(m["type"], ":", m["role"]))
		}
		return out
	}
	if got := strings.Join(kinds(f.requests[1]), " "); got != "message:user reasoning:<nil> message:assistant function_call:<nil> function_call_output:<nil>" {
		t.Errorf("second input %s", got)
	}
	req.Model = "gpt-test-luna"
	if _, err := c.Complete(ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(kinds(f.requests[2]), " "); strings.Contains(got, "reasoning") {
		t.Errorf("another model was handed the reasoning: %s", got)
	}
}

func TestChatGPTStreamFailures(t *testing.T) {
	f, c, _ := newChatGPTTest(t)
	signIn(t, f, c)
	ctx := context.Background()
	limit := `{"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"limit","param":null}}`
	f.script = []fakeAnswer{
		{status: 429, body: limit},
		{events: []string{`{"type":"response.output_text.delta","output_index":0,"delta":"half"}`}},
		{events: []string{`{"type":"response.output_text.delta","output_index":0,"delta":"x"}`, `{"type":"response.failed","response":{"status":"failed","error":{"code":"subscription_sharing_usage_limit_exceeded","message":"limit"}}}`}},
		{status: 403, body: `{"detail":"Not available in your region"}`},
	}
	if _, err := c.Stream(ctx, Request{Model: "m1"}); err == nil || !strings.Contains(err.Error(), "usage limit") {
		t.Errorf("limit: %v", err)
	}
	if len(f.requests) != 1 {
		t.Errorf("a usage limit was asked again: %d", len(f.requests))
	}
	st, err := c.Stream(ctx, Request{Model: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := collectStream(t, st); err == nil || !strings.Contains(err.Error(), "cut off") {
		t.Errorf("cut stream: %v", err)
	}
	st, _ = c.Stream(ctx, Request{Model: "m1"})
	if _, err := collectStream(t, st); err == nil || !strings.Contains(err.Error(), "usage limit") {
		t.Errorf("failed mid-stream: %v", err)
	}
	if _, err := c.Stream(ctx, Request{Model: "m1"}); err == nil || !strings.Contains(err.Error(), "Not available in your region") {
		t.Errorf("detail: %v", err)
	}

	// A field the route refuses is dropped for that model and asked again.
	f.script = []fakeAnswer{{status: 400, body: `{"error":{"code":"subscription_sharing_unsupported_capability","param":"prompt_cache_key","message":"no"}}`}}
	n := len(f.requests)
	if _, err := c.Complete(ctx, Request{Model: "m-drop", Cache: CachePolicy{Enabled: true, Key: "k"}}); err != nil {
		t.Fatal(err)
	}
	if len(f.requests) != n+2 {
		t.Fatalf("requests %d", len(f.requests)-n)
	}
	if _, ok := f.requests[n+1]["prompt_cache_key"]; ok {
		t.Error("the refused field was sent again")
	}
	if _, err := c.Complete(ctx, Request{Model: "m-drop", Cache: CachePolicy{Enabled: true, Key: "k"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.requests[n+2]["prompt_cache_key"]; ok {
		t.Error("the refused field came back on the next request")
	}
	// One Silo cannot do without is the error.
	f.script = []fakeAnswer{{status: 400, body: `{"error":{"code":"subscription_sharing_unsupported_capability","param":"tools","message":"no"}}`}}
	if _, err := c.Stream(ctx, Request{Model: "m-drop"}); err == nil || !strings.Contains(err.Error(), "not supported on a ChatGPT plan (tools)") {
		t.Errorf("tools refused: %v", err)
	}
}

func TestChatGPTRefresh(t *testing.T) {
	f, c, _ := newChatGPTTest(t)
	f.accessLife = []int{1} // the first access token is as good as gone
	signIn(t, f, c)
	ctx := context.Background()
	// Many requests at once renew once: the refresh token rotates.
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for range 6 {
		wg.Go(func() {
			_, err := c.Complete(ctx, Request{Model: "m"})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if f.refreshes != 1 {
		t.Errorf("refreshed %d times", f.refreshes)
	}
	// A token OpenAI refuses before it runs out is renewed and the request
	// made again.
	rec := c.store.rec
	f.mu.Lock()
	f.reject401 = rec.AccessToken
	f.mu.Unlock()
	if _, err := c.Complete(ctx, Request{Model: "m"}); err != nil {
		t.Fatal(err)
	}
	if f.refreshes != 2 {
		t.Errorf("refreshed %d times", f.refreshes)
	}
	// A refresh token that is over ends the sign-in; the status says so and
	// the registration stays.
	f.refuse = "refresh_token_expired"
	f.mu.Lock()
	f.reject401 = c.store.rec.AccessToken
	f.mu.Unlock()
	_, err := c.Complete(ctx, Request{Model: "m"})
	if err == nil || !strings.Contains(err.Error(), "refresh_token_expired") || strings.Contains(err.Error(), "rt-") {
		t.Errorf("dead refresh: %v", err)
	}
	st, _ := c.AccountStatus(ctx)
	if st.SignedIn || !strings.Contains(st.Problem, "sign in again") {
		t.Errorf("status %+v", st)
	}
	if got := c.SignInMethods(); got[0].ID != chatgptMethodSaved {
		t.Errorf("methods %+v", got)
	}
}

func TestChatGPTModels(t *testing.T) {
	f, c, _ := newChatGPTTest(t)
	ctx := context.Background()
	if _, err := c.ListModels(ctx); err == nil {
		t.Error("listed models signed out")
	}
	signIn(t, f, c)
	models, err := c.ListModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[0].ID != "gpt-test-sol" || models[0].Name != "GPT Test Sol" || models[1].ID != "gpt-test-luna" || models[0].Kind != KindText {
		t.Errorf("models %+v", models)
	}
	if got, _ := c.ThinkingLevels(ctx, "gpt-test-sol"); strings.Join(got, ",") != "low,high,xhigh" {
		t.Errorf("sol levels %v", got)
	}
	if got, _ := c.ThinkingLevels(ctx, "gpt-test-luna"); strings.Join(got, ",") != "low,medium,high" {
		t.Errorf("luna levels %v", got)
	}
}
