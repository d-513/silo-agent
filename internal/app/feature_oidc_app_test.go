package app_test

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"connectrpc.com/connect"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/gen/silo/v1/silov1connect"
	"silo.agent/internal/apptest"
	"silo.agent/internal/auth/oidctest"
)

// appSignIn walks the iOS app's browser sheet through single sign-on started
// with the challenge of verifier, and returns the silo:// address the sheet
// hands the app, and the sheet's own client.
func appSignIn(t *testing.T, h *apptest.H, query string) (*url.URL, *http.Client) {
	t.Helper()
	_, hc := h.Browser()
	hc.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return http.ErrUseLastResponse
		}
		return nil
	}
	res, err := hc.Get(h.URL + "/auth/oidc/start?" + query)
	if err != nil {
		t.Fatalf("app round trip: %v", err)
	}
	res.Body.Close()
	loc, err := url.Parse(res.Header.Get("Location"))
	if err != nil || res.StatusCode != http.StatusFound || loc.Scheme != "silo" || loc.Host != "signed-in" {
		t.Fatalf("app round trip ended with %d at %q (%v)", res.StatusCode, res.Header.Get("Location"), err)
	}
	return loc, hc
}

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestOIDCSignsInANativeApp(t *testing.T) {
	h, idp := oidcHarness(t, "")
	idp.SignInAs(oidctest.Identity{Subject: "sub-admin", Email: h.Email, Verified: oidctest.Yes})
	verifier := strings.Repeat("v", 50)

	loc, sheet := appSignIn(t, h, "app="+challengeOf(verifier))
	ticket := loc.Query().Get("ticket")
	if ticket == "" {
		t.Fatalf("no ticket in %s", loc)
	}
	// The browser sheet is not signed in: its cookies are not the app's.
	sheetUI := silov1connect.NewUIClient(sheet, h.URL)
	if _, err := whoAmI(sheetUI); code(err) != connect.CodeUnauthenticated {
		t.Fatalf("the browser sheet was signed in: %v", err)
	}

	// A ticket without the verifier is spent and signs nobody in.
	thief, _ := h.Browser()
	if _, err := thief.RedeemSignInTicket(h.Ctx(), rq(&v1.RedeemSignInTicketRequest{Ticket: ticket, Verifier: "guess"})); code(err) != connect.CodeUnauthenticated {
		t.Fatalf("redeemed with the wrong verifier: %v", err)
	}
	app, _ := h.Browser()
	if _, err := app.RedeemSignInTicket(h.Ctx(), rq(&v1.RedeemSignInTicketRequest{Ticket: ticket, Verifier: verifier})); code(err) != connect.CodeUnauthenticated {
		t.Fatalf("a ticket tried with the wrong verifier was still good: %v", err)
	}

	// A fresh one, with its verifier, signs the app in, once.
	loc, _ = appSignIn(t, h, "app="+challengeOf(verifier))
	ticket = loc.Query().Get("ticket")
	res, err := app.RedeemSignInTicket(h.Ctx(), rq(&v1.RedeemSignInTicketRequest{Ticket: ticket, Verifier: verifier}))
	if err != nil || res.Msg.GetUser().GetEmail() != h.Email {
		t.Fatalf("redeem: %+v %v", res, err)
	}
	me, err := whoAmI(app)
	if err != nil || me.GetEmail() != h.Email {
		t.Fatalf("Me after redeem = %+v %v", me, err)
	}
	list, _ := app.ListSessions(h.Ctx(), rq(&v1.ListSessionsRequest{}))
	if m := list.Msg.GetSessions()[0].GetMethod(); m != "oidc" {
		t.Fatalf("session method %q", m)
	}
	other, _ := h.Browser()
	if _, err := other.RedeemSignInTicket(h.Ctx(), rq(&v1.RedeemSignInTicketRequest{Ticket: ticket, Verifier: verifier})); code(err) != connect.CodeUnauthenticated {
		t.Fatalf("a ticket was redeemed twice: %v", err)
	}
}

func TestOIDCNativeAppFailuresEndInTheApp(t *testing.T) {
	h, idp := oidcHarness(t, "  auto_create: false\n")
	idp.SignInAs(oidctest.Identity{Subject: "sub-nobody", Email: "nobody@test.local", Verified: oidctest.Yes})
	loc, _ := appSignIn(t, h, "app="+challengeOf("some-verifier-some-verifier-some-verifier"))
	if loc.Query().Get("error") != "oidc_no_account" || loc.Query().Get("ticket") != "" {
		t.Fatalf("landed at %s", loc)
	}
	// A challenge that is not one is refused before the provider is asked.
	loc, _ = appSignIn(t, h, "app=short")
	if loc.Query().Get("error") != "oidc_failed" {
		t.Fatalf("a bad challenge landed at %s", loc)
	}
	// The web's round trip is unchanged.
	idp.SignInAs(oidctest.Identity{Subject: "sub-admin", Email: h.Email, Verified: oidctest.Yes})
	if got, c := oidcSignIn(t, h, ""); got != "/" {
		t.Fatalf("web landed at %q", got)
	} else if _, err := whoAmI(c); err != nil {
		t.Fatalf("web sign-in: %v", err)
	}
}
