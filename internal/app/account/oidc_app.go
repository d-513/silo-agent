package account

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/app/access"
	"silo.agent/internal/db"
	"silo.agent/internal/ids"
)

// Single sign-on for a native app (iOS). The app runs the same round trip in
// a system browser sheet, whose cookies are not the app's, so the callback
// cannot sign the app in by setting a cookie. It hands the app a ticket
// instead, on the app's own URL scheme, and the app trades it for a session
// with RedeemSignInTicket.
//
// The ticket alone is worth nothing: the app starts the sign-in with
// app=<challenge>, the SHA-256 of a verifier only it holds (PKCE's S256), and
// the ticket is redeemed only with that verifier. So another app that claims
// the silo:// scheme and catches the link cannot use it. A ticket is single
// use and lasts appTicketLife. The round trip itself stays bound to the
// browser sheet that started it by the silo_oidc cookie, as on the web.
const (
	// AppSignInURL is where an app's sign-in ends: the app's scheme, which
	// the browser sheet hands back to the app.
	AppSignInURL = "silo://signed-in"

	appStatePrefix = "app-"
	appTicketLife  = 60 * time.Second
)

// appChallenge is a PKCE S256 challenge: 43 base64url characters.
var appChallenge = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

type appTicket struct {
	user, challenge string
	exp             time.Time
}

// appFlow reports whether a round trip's state is a native app's.
func appFlow(state string) bool { return strings.HasPrefix(state, appStatePrefix) }

// appFail ends an app's round trip with a failure code the app words itself,
// like the web's /signin?error=.
func appFail(w http.ResponseWriter, r *http.Request, code string) {
	http.Redirect(w, r, AppSignInURL+"?error="+url.QueryEscape(code), http.StatusFound)
}

// appHandOff gives the app a ticket for u in place of a session cookie.
func (s *Service) appHandOff(w http.ResponseWriter, r *http.Request, u *db.User, challenge string) {
	ticket := ids.Token()
	now := time.Now()
	s.oidc.mu.Lock()
	if s.oidc.tickets == nil {
		s.oidc.tickets = map[string]appTicket{}
	}
	for k, t := range s.oidc.tickets {
		if now.After(t.exp) {
			delete(s.oidc.tickets, k)
		}
	}
	s.oidc.tickets[ids.Hash(ticket)] = appTicket{user: u.ID, challenge: challenge, exp: now.Add(appTicketLife)}
	s.oidc.mu.Unlock()
	http.Redirect(w, r, AppSignInURL+"?ticket="+url.QueryEscape(ticket), http.StatusFound)
}

var errTicket = errors.New("that sign-in has expired or was already used; sign in again")

// RedeemSignInTicket signs the app in with a ticket from appHandOff and the
// verifier it started the sign-in with. The ticket is spent by the first try,
// right or wrong.
func (s *Service) RedeemSignInTicket(ctx context.Context, req *connect.Request[v1.RedeemSignInTicketRequest]) (*connect.Response[v1.SignInResponse], error) {
	ticket, verifier := req.Msg.GetTicket(), req.Msg.GetVerifier()
	if ticket == "" || verifier == "" {
		return nil, invalid("ticket and verifier required")
	}
	key := ids.Hash(ticket)
	s.oidc.mu.Lock()
	t, ok := s.oidc.tickets[key]
	delete(s.oidc.tickets, key)
	s.oidc.mu.Unlock()
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	if !ok || time.Now().After(t.exp) || subtle.ConstantTimeCompare([]byte(got), []byte(t.challenge)) != 1 {
		return nil, connect.NewError(connect.CodeUnauthenticated, errTicket)
	}
	if !s.cfg().OIDC.On() {
		return nil, refused("single sign-on is not set up on this server")
	}
	var u db.User
	if err := s.db.Where("id = ?", t.user).Limit(1).Find(&u).Error; err != nil {
		return nil, err
	}
	if u.ID == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errTicket)
	}
	if u.Disabled {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("this account is disabled; ask an admin"))
	}
	if err := s.signIn(access.ResponseWriter(ctx), access.Request(ctx), &u, MethodOIDC); err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1.SignInResponse{User: protoUser(&u)}), nil
}
