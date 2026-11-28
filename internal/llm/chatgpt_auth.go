package llm

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
)

// Sign in with ChatGPT, the flow OpenAI documents for open-source tools that
// spend a person's ChatGPT plan (developers.openai.com/siwc/token-sharing-open-source).
// The first sign-in registers Silo as an agent of that account
// (client_id=dynamic_agent_client); the callback hands back the client id
// OpenAI issued, which every later sign-in, refresh and sign-out uses. The
// redirect has to be a loopback address on the machine with the browser,
// which is not the control plane's: the browser ends on a page that does not
// load, and the operator pastes its address here. The control plane holds the
// PKCE verifier, so the code is exchanged here and nothing else moves.
//
// What a sign-in leaves is a file in the provider's directory, never
// silo.yaml: the refresh token is replaced on every refresh (hourly), and
// one control plane serializes its refreshes (chatgptStore).

const (
	chatgptIssuer    = "https://auth.openai.com"
	chatgptResource  = "https://api.openai.com/v1"
	chatgptRedirect  = "http://127.0.0.1:1455/auth/callback"
	chatgptDynamic   = "dynamic_agent_client"
	chatgptAgentName = "Silo"
	chatgptPlanScope = "chatgpt.tokens.use.direct"
	chatgptScopes    = "openid profile email offline_access resource.invoke " + chatgptPlanScope

	chatgptMethodSaved = "saved"
	chatgptMethodNew   = "new"

	// chatgptSignInWait is how long a begun sign-in waits for its address.
	chatgptSignInWait = 10 * time.Minute
	// chatgptRefreshAhead is how long before the access token runs out it is
	// renewed.
	chatgptRefreshAhead = 5 * time.Minute
	chatgptAuthTimeout  = 30 * time.Second
)

// chatgptRecord is the saved sign-in, the record the docs describe plus when
// the access token runs out. Tokens are cleared on sign-out; the account and
// the client id OpenAI issued stay, so the next sign-in reuses the client.
type chatgptRecord struct {
	Email        string    `json:"email,omitempty"`
	Issuer       string    `json:"issuer,omitempty"`
	Subject      string    `json:"subject,omitempty"`
	ClientID     string    `json:"client_id,omitempty"`
	HostID       string    `json:"ext_agent_host_id"`
	IDToken      string    `json:"id_token,omitempty"`
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	TokenType    string    `json:"token_type,omitempty"`
	ExpiresIn    int       `json:"expires_in,omitempty"`
	Scopes       []string  `json:"scopes,omitempty"`
	SavedAt      time.Time `json:"saved_at,omitzero"`
	ExpiresAt    time.Time `json:"expires_at,omitzero"`
	// EarliestRefresh is the token response's earliest_refresh_at: no
	// renewal before it unless OpenAI refused the token.
	EarliestRefresh time.Time `json:"earliest_refresh_at,omitzero"`
	// Problem is why the sign-in stopped working (a refresh OpenAI refused,
	// a sign-out it did not confirm), in words for the operator.
	Problem string `json:"problem,omitempty"`
}

func (r *chatgptRecord) signedIn() bool { return r != nil && r.RefreshToken != "" }

func (r *chatgptRecord) planAllowed() bool { return slices.Contains(r.Scopes, chatgptPlanScope) }

// chatgptStore is one directory's sign-in. Every client built for the
// directory shares it, so refreshes of the rotating token are one at a time.
type chatgptStore struct {
	dir    string
	issuer string
	mu     sync.Mutex
	rec    *chatgptRecord
	// seen is the file's modification time when rec was read or written: a
	// file changed on disk (copied in by hand) is read again.
	seen time.Time
	// pending is the sign-in waiting for its address.
	pending *chatgptPending
}

type chatgptPending struct {
	method, state, nonce, verifier, clientID string
	at                                       time.Time
}

var chatgptStores = struct {
	sync.Mutex
	m map[string]*chatgptStore
}{m: map[string]*chatgptStore{}}

func chatgptStoreFor(dir, issuer string) *chatgptStore {
	chatgptStores.Lock()
	defer chatgptStores.Unlock()
	key := dir + "\x00" + issuer
	s := chatgptStores.m[key]
	if s == nil {
		s = &chatgptStore{dir: dir, issuer: issuer}
		chatgptStores.m[key] = s
	}
	return s
}

func (s *chatgptStore) path() string { return filepath.Join(s.dir, "credentials.json") }

// load reads the record, again only when the file changed; a missing file
// is a host with no sign-in yet. Called with mu held.
func (s *chatgptStore) load() (*chatgptRecord, error) {
	var mod time.Time
	if info, err := os.Stat(s.path()); err == nil {
		mod = info.ModTime()
	}
	if s.rec != nil && mod.Equal(s.seen) {
		return s.rec, nil
	}
	raw, err := os.ReadFile(s.path())
	rec := &chatgptRecord{}
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("read the ChatGPT sign-in: %w", err)
	default:
		if err := json.Unmarshal(raw, rec); err != nil {
			return nil, fmt.Errorf("the ChatGPT sign-in in %s is not readable: %w", s.path(), err)
		}
	}
	s.rec, s.seen = rec, mod
	return rec, nil
}

// save writes the record owner-only and atomically. Called with mu held.
func (s *chatgptStore) save(rec *chatgptRecord) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".credentials-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), s.path()); err != nil {
		return err
	}
	s.rec = rec
	if info, err := os.Stat(s.path()); err == nil {
		s.seen = info.ModTime()
	}
	return nil
}

// hostID is this installation's ext_agent_host_id, made once and kept for
// good: signing out or in again is the same host. Called with mu held.
func (s *chatgptStore) hostID(rec *chatgptRecord) (string, error) {
	if rec.HostID != "" {
		return rec.HostID, nil
	}
	next := *rec
	next.HostID = "urn:uuid:" + uuid.NewString()
	if err := s.save(&next); err != nil {
		return "", fmt.Errorf("keep this server's ChatGPT host id: %w", err)
	}
	*rec = next
	return rec.HostID, nil
}

// chatgptDiscovery is the issuer's OpenID configuration, kept for an hour.
type chatgptDiscovery struct {
	at         time.Time
	provider   *oidc.Provider
	revocation string
}

var chatgptProviders = struct {
	sync.Mutex
	m map[string]chatgptDiscovery
}{m: map[string]chatgptDiscovery{}}

var chatgptHTTP = &http.Client{Timeout: chatgptAuthTimeout}

func chatgptProvider(ctx context.Context, issuer string) (chatgptDiscovery, error) {
	chatgptProviders.Lock()
	d, ok := chatgptProviders.m[issuer]
	chatgptProviders.Unlock()
	if ok && time.Since(d.at) < time.Hour {
		return d, nil
	}
	ctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, chatgptHTTP), chatgptAuthTimeout)
	defer cancel()
	p, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return chatgptDiscovery{}, fmt.Errorf("reach OpenAI's sign-in: %w", err)
	}
	var extra struct {
		Revocation string `json:"revocation_endpoint"`
	}
	_ = p.Claims(&extra)
	d = chatgptDiscovery{at: time.Now(), provider: p, revocation: extra.Revocation}
	chatgptProviders.Lock()
	chatgptProviders.m[issuer] = d
	chatgptProviders.Unlock()
	return d, nil
}

func (c *chatgptClient) SignInMethods() []SignInMethod {
	s := c.store
	s.mu.Lock()
	rec, _ := s.load()
	s.mu.Unlock()
	if rec != nil && rec.ClientID != "" {
		who := "the ChatGPT account Silo was registered with"
		if rec.Email != "" {
			who = rec.Email
		}
		return []SignInMethod{
			{ID: chatgptMethodSaved, Label: "Sign in", Description: "Signs in again as " + who + "."},
			{ID: chatgptMethodNew, Label: "Use another account", Description: "Registers Silo with a different ChatGPT account or workspace, which then replaces " + who + " on this server."},
		}
	}
	return []SignInMethod{
		{ID: chatgptMethodNew, Label: "Continue with ChatGPT", Description: "Registers Silo with your ChatGPT account and asks to use your plan: OpenAI asks you to name it and to allow it."},
	}
}

func (c *chatgptClient) AccountStatus(ctx context.Context) (AccountStatus, error) {
	s := c.store
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.load()
	if err != nil {
		return AccountStatus{Problem: err.Error()}, nil
	}
	st := AccountStatus{SignedIn: rec.signedIn(), Method: "chatgpt", Email: rec.Email, Problem: rec.Problem}
	if st.SignedIn && !rec.planAllowed() && st.Problem == "" {
		st.Problem = "The sign-in did not allow Silo to use your ChatGPT plan. Sign in again and allow it."
	}
	return st, nil
}

func (c *chatgptClient) BeginSignIn(ctx context.Context, method string) (SignInStep, error) {
	d, err := chatgptProvider(ctx, c.store.issuer)
	if err != nil {
		return SignInStep{}, err
	}
	s := c.store
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.load()
	if err != nil {
		return SignInStep{}, err
	}
	host, err := s.hostID(rec)
	if err != nil {
		return SignInStep{}, err
	}
	if method == "" {
		method = chatgptMethodSaved
	}
	saved := method == chatgptMethodSaved && rec.ClientID != ""
	p := &chatgptPending{method: method, state: chatgptRandom(), nonce: chatgptRandom(), verifier: chatgptRandom() + chatgptRandom(), at: time.Now()}
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("redirect_uri", chatgptRedirect)
	q.Set("scope", chatgptScopes)
	q.Set("resource", chatgptResource)
	q.Set("state", p.state)
	q.Set("nonce", p.nonce)
	q.Set("code_challenge_method", "S256")
	sum := sha256.Sum256([]byte(p.verifier))
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	q.Set("ext_agent_host_id", host)
	if saved {
		p.clientID = rec.ClientID
		q.Set("client_id", rec.ClientID)
		if rec.IDToken != "" {
			q.Set("id_token_hint", rec.IDToken)
		}
		if rec.Email != "" {
			q.Set("login_hint", rec.Email)
		}
	} else {
		p.method = chatgptMethodNew
		q.Set("client_id", chatgptDynamic)
		q.Set("agent_name_hint", chatgptAgentName)
	}
	s.pending = p
	return SignInStep{URL: d.provider.Endpoint().AuthURL + "?" + q.Encode(), Paste: PasteAddress}, nil
}

func chatgptRandom() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// chatgptCallback reads what the operator pasted: the address the browser
// ended on, or only its query.
func chatgptCallback(pasted string) (url.Values, error) {
	pasted = strings.TrimSpace(pasted)
	if pasted == "" {
		return nil, errors.New("paste the address your browser ended on")
	}
	raw := pasted
	if i := strings.IndexByte(raw, '?'); i >= 0 {
		raw = raw[i+1:]
	}
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		raw = raw[:i]
	}
	q, err := url.ParseQuery(raw)
	if err != nil || (q.Get("code") == "" && q.Get("error") == "") || q.Get("state") == "" {
		return nil, errors.New("that is not the address the sign-in ended on: paste the whole address from the browser's address bar, starting " + chatgptRedirect)
	}
	return q, nil
}

func (c *chatgptClient) FinishSignIn(ctx context.Context, pasted string) (map[string]string, error) {
	q, err := chatgptCallback(pasted)
	if err != nil {
		return nil, err
	}
	d, err := chatgptProvider(ctx, c.store.issuer)
	if err != nil {
		return nil, err
	}
	s := c.store
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pending
	if p == nil || time.Since(p.at) > chatgptSignInWait {
		s.pending = nil
		return nil, errors.New("the sign-in ran out; start it again")
	}
	if q.Get("state") != p.state {
		return nil, errors.New("that address is from another sign-in; use the page this one opened, or start again")
	}
	s.pending = nil
	if e := q.Get("error"); e != "" {
		if e == "access_denied" {
			return nil, errors.New("the sign-in was declined in the browser; nothing changed")
		}
		return nil, fmt.Errorf("OpenAI ended the sign-in: %s", chatgptSafe(e))
	}
	clientID := p.clientID
	if got := q.Get("client_id"); p.method == chatgptMethodNew {
		if got == "" || got == chatgptDynamic {
			return nil, errors.New("OpenAI did not finish registering Silo (no client id came back); start again")
		}
		clientID = got
	} else if got != "" && got != clientID {
		return nil, errors.New("OpenAI answered for another registration; nothing was changed. To switch accounts, use Use another account")
	}
	rec, err := s.load()
	if err != nil {
		return nil, err
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"code":          {q.Get("code")},
		"code_verifier": {p.verifier},
		"redirect_uri":  {chatgptRedirect},
		"resource":      {chatgptResource},
	}
	tok, err := chatgptToken(ctx, d.provider.Endpoint().TokenURL, form)
	if err != nil {
		var te *chatgptTokenError
		if errors.As(err, &te) && te.Code == "invalid_grant" {
			return nil, errors.New("OpenAI did not take that code (it may have been used or have run out); start the sign-in again")
		}
		return nil, err
	}
	vctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, chatgptHTTP), chatgptAuthTimeout)
	defer cancel()
	idt, err := d.provider.Verifier(&oidc.Config{ClientID: clientID}).Verify(vctx, tok.IDToken)
	if err != nil {
		return nil, fmt.Errorf("OpenAI's answer did not check out: %w", err)
	}
	if idt.Nonce != p.nonce {
		return nil, errors.New("OpenAI's answer did not check out: it belongs to another sign-in")
	}
	var claims struct {
		Email string `json:"email"`
	}
	_ = idt.Claims(&claims)
	if p.method == chatgptMethodSaved && rec.Subject != "" && idt.Subject != rec.Subject {
		return nil, errors.New("that is a different ChatGPT account from the one Silo is registered with; nothing was changed. To switch, use Use another account")
	}
	next := *rec
	next.Email, next.Issuer, next.Subject, next.ClientID = claims.Email, idt.Issuer, idt.Subject, clientID
	next.IDToken = tok.IDToken
	next.Problem = ""
	tok.apply(&next)
	if err := s.save(&next); err != nil {
		return nil, fmt.Errorf("the sign-in worked, but keeping it did not: %w", err)
	}
	chatgptForgetModels(c.store)
	if !next.planAllowed() {
		return nil, errors.New("signed in, but the sign-in did not allow Silo to use your ChatGPT plan: sign in again and allow it")
	}
	return nil, nil
}

func (c *chatgptClient) SignOut(ctx context.Context) ([]string, error) {
	s := c.store
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.load()
	if err != nil {
		return nil, err
	}
	s.pending = nil
	if !rec.signedIn() && rec.AccessToken == "" {
		return nil, nil
	}
	problem := ""
	if err := chatgptRevoke(ctx, s.issuer, rec); err != nil {
		problem = "Signed out here, but OpenAI did not confirm it ended the session (" + err.Error() + "). To be sure, disconnect Silo in ChatGPT → Settings."
	}
	next := *rec
	next.IDToken, next.AccessToken, next.RefreshToken, next.TokenType = "", "", "", ""
	next.ExpiresIn, next.Scopes, next.ExpiresAt, next.EarliestRefresh = 0, nil, time.Time{}, time.Time{}
	next.Problem = problem
	if err := s.save(&next); err != nil {
		return nil, err
	}
	chatgptForgetModels(c.store)
	return nil, nil
}

// chatgptRevoke ends the renewable session, trying twice.
func chatgptRevoke(ctx context.Context, issuer string, rec *chatgptRecord) error {
	if rec.RefreshToken == "" {
		return nil
	}
	d, err := chatgptProvider(ctx, issuer)
	if err != nil {
		return err
	}
	if d.revocation == "" {
		return errors.New("OpenAI names no revocation endpoint")
	}
	form := url.Values{"token": {rec.RefreshToken}, "token_type_hint": {"refresh_token"}, "client_id": {rec.ClientID}}
	for try := 0; ; try++ {
		err = chatgptPost(ctx, d.revocation, form, nil)
		var te *chatgptTokenError
		if err == nil || (errors.As(err, &te) && te.Status < 500) || try == 1 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// chatgptTokens is the token endpoint's answer.
type chatgptTokens struct {
	AccessToken     string          `json:"access_token"`
	RefreshToken    string          `json:"refresh_token"`
	IDToken         string          `json:"id_token"`
	TokenType       string          `json:"token_type"`
	ExpiresIn       int             `json:"expires_in"`
	Scope           string          `json:"scope"`
	EarliestRefresh json.RawMessage `json:"earliest_refresh_at"`
}

// apply puts a token answer on the record: the access token, its expiry,
// the scopes and the rotating refresh token together.
func (t *chatgptTokens) apply(rec *chatgptRecord) {
	now := time.Now().UTC()
	rec.AccessToken, rec.TokenType, rec.ExpiresIn = t.AccessToken, t.TokenType, t.ExpiresIn
	if t.RefreshToken != "" {
		rec.RefreshToken = t.RefreshToken
	}
	if t.IDToken != "" {
		rec.IDToken = t.IDToken
	}
	if t.Scope != "" {
		rec.Scopes = strings.Fields(t.Scope)
		slices.Sort(rec.Scopes)
	}
	life := time.Duration(t.ExpiresIn) * time.Second
	if life <= 0 {
		life = time.Hour
	}
	rec.SavedAt, rec.ExpiresAt = now, now.Add(life)
	rec.EarliestRefresh = chatgptTime(t.EarliestRefresh)
}

// chatgptTime reads a time OpenAI sends as Unix seconds or RFC 3339.
func chatgptTime(raw json.RawMessage) time.Time {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if s == "" || s == "null" {
		return time.Time{}
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil && n > 0 {
		return time.Unix(int64(n), 0).UTC()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	return time.Time{}
}

// chatgptTokenError is a refusal from the sign-in's endpoints.
type chatgptTokenError struct {
	Status int
	Code   string
	Text   string
}

func (e *chatgptTokenError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("OpenAI's sign-in refused (%s)", e.Code)
	}
	return fmt.Sprintf("OpenAI's sign-in answered http %d", e.Status)
}

func chatgptToken(ctx context.Context, endpoint string, form url.Values) (*chatgptTokens, error) {
	var tok chatgptTokens
	if err := chatgptPost(ctx, endpoint, form, &tok); err != nil {
		return nil, err
	}
	if tok.AccessToken == "" {
		return nil, errors.New("OpenAI's sign-in answered without a token")
	}
	return &tok, nil
}

// chatgptPost sends one form to the sign-in and reads its JSON answer into
// out. An error carries OpenAI's code, never the body (it can hold a token).
func chatgptPost(ctx context.Context, endpoint string, form url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, chatgptAuthTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := chatgptHTTP.Do(req)
	if err != nil {
		return fmt.Errorf("reach OpenAI's sign-in: %w", chatgptNetErr(err))
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error any    `json:"error"`
			Code  string `json:"code"`
		}
		_ = json.Unmarshal(body, &e)
		te := &chatgptTokenError{Status: res.StatusCode, Code: e.Code}
		switch v := e.Error.(type) {
		case string:
			te.Code = v
		case map[string]any:
			if code, ok := v["code"].(string); ok {
				te.Code = code
			}
		}
		te.Code = chatgptSafe(te.Code)
		return te
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("OpenAI's sign-in answered something unreadable: %w", err)
	}
	return nil
}

// chatgptNetErr drops the address from a transport error: a form's URL has
// no secret, but the error should read as what happened.
func chatgptNetErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// chatgptSafe keeps a code from a provider to a short plain word.
func chatgptSafe(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '_' || r == '-' || r == '.' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
		if b.Len() >= 64 {
			break
		}
	}
	return b.String()
}

// chatgptDeadRefresh are the refresh refusals after which the sign-in is
// over: the tokens are dropped and a person signs in again.
var chatgptDeadRefresh = map[string]bool{
	"invalid_grant": true, "invalid_refresh_token": true, "token_expired": true,
	"refresh_token_expired": true, "refresh_token_invalidated": true, "refresh_token_reused": true,
}

// errChatGPTSignedOut is a request made while nobody is signed in.
var errChatGPTSignedOut = errors.New("nobody is signed in to ChatGPT: an admin signs in under Admin → Settings → Models → Providers → ChatGPT plan")

// token is the access token to send, renewed first when it is about to run
// out (or, with force, because OpenAI just refused it).
func (s *chatgptStore) token(ctx context.Context, force string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.load()
	if err != nil {
		return "", err
	}
	if !rec.signedIn() {
		if rec.Problem != "" {
			return "", errors.New(rec.Problem)
		}
		return "", errChatGPTSignedOut
	}
	if !rec.planAllowed() {
		return "", errors.New("the ChatGPT sign-in did not allow Silo to use the plan: an admin signs in again and allows it")
	}
	now := time.Now()
	stale := now.Add(chatgptRefreshAhead).After(rec.ExpiresAt)
	if force != "" && force != rec.AccessToken {
		// Another request renewed it meanwhile.
		return rec.AccessToken, nil
	}
	if force == "" && (!stale || (now.Before(rec.EarliestRefresh) && now.Before(rec.ExpiresAt))) {
		return rec.AccessToken, nil
	}
	d, err := chatgptProvider(ctx, s.issuer)
	if err != nil {
		if now.Before(rec.ExpiresAt) && force == "" {
			return rec.AccessToken, nil
		}
		return "", err
	}
	tok, err := chatgptToken(ctx, d.provider.Endpoint().TokenURL, url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {rec.ClientID},
		"refresh_token": {rec.RefreshToken},
		"resource":      {chatgptResource},
	})
	var te *chatgptTokenError
	switch {
	case err == nil:
	case errors.As(err, &te) && (chatgptDeadRefresh[te.Code] || te.Code == "invalid_client"):
		next := *rec
		next.AccessToken, next.RefreshToken, next.ExpiresAt, next.EarliestRefresh = "", "", time.Time{}, time.Time{}
		next.Problem = "The ChatGPT sign-in has ended (" + te.Code + "): sign in again."
		_ = s.save(&next)
		chatgptForgetModels(s)
		return "", errors.New(next.Problem + " An admin does it under Admin → Settings → Models → Providers")
	default:
		// A network failure or OpenAI being down keeps everything: the token
		// still in date is used, a later request renews.
		if now.Before(rec.ExpiresAt) && force == "" {
			return rec.AccessToken, nil
		}
		return "", fmt.Errorf("renew the ChatGPT sign-in: %w", err)
	}
	next := *rec
	tok.apply(&next)
	next.Problem = ""
	if err := s.save(&next); err != nil {
		return "", fmt.Errorf("keep the renewed ChatGPT sign-in: %w", err)
	}
	return next.AccessToken, nil
}
