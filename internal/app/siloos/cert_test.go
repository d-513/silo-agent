package siloos

import (
	"context"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"silo.agent/internal/caddy"
	"silo.agent/internal/config"
)

// Admin hears when Let's Encrypt has not certified public_url's name and
// Caddy's own authority stands in, and when Caddy has no certificate at all.
func TestCertSaysWhoCertifiesTheName(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	own := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	at := []string{strings.TrimPrefix(srv.URL, "https://")}
	ctx := context.Background()
	acme := caddy.Site{Host: "silo.example.com", Issuer: caddy.IssuerACME}

	s := &Service{caddyAt: at}
	if got := s.certOf(ctx, config.Config{}, acme, own, true); got != "fallback" {
		t.Errorf("Let's Encrypt asked for, own authority served: %q", got)
	}
	if got := s.certOf(ctx, config.Config{}, acme, "", false); got != "fallback" {
		t.Errorf("within a minute the last answer stands: %q", got)
	}
	s = &Service{caddyAt: at}
	if got := s.certOf(ctx, config.Config{}, caddy.Site{Host: "silo.example.com", Issuer: caddy.IssuerInternal}, own, true); got != "wanted" {
		t.Errorf("own authority asked for and served: %q", got)
	}
	s = &Service{caddyAt: at}
	if got := s.certOf(ctx, config.Config{}, acme, "", true); got != "wanted" {
		t.Errorf("someone else's certificate under Let's Encrypt: %q", got)
	}

	// No certificate: not a failure while it may still be being made.
	refuse := httptest.NewUnstartedServer(http.NotFoundHandler())
	refuse.TLS = &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return nil, errors.New("none") }}
	refuse.StartTLS()
	defer refuse.Close()
	s = &Service{caddyAt: []string{strings.TrimPrefix(refuse.URL, "https://")}}
	if got := s.certOf(ctx, config.Config{}, acme, own, true); got != "" {
		t.Errorf("just loaded, no certificate yet: %q", got)
	}
	s.certAt, s.loadedAt = time.Time{}, time.Now().Add(-2*certSettle)
	if got := s.certOf(ctx, config.Config{}, acme, own, false); got != "none" {
		t.Errorf("long after the load, no certificate: %q", got)
	}
	plain := httptest.NewServer(http.NotFoundHandler()) // speaks no TLS
	defer plain.Close()
	s = &Service{caddyAt: []string{strings.TrimPrefix(plain.URL, "http://")}}
	if got := s.certOf(ctx, config.Config{}, acme, own, true); got != "" {
		t.Errorf("no TLS there is not knowing: %q", got)
	}
	s = &Service{caddyAt: []string{"127.0.0.1:1"}}
	if got := s.certOf(ctx, config.Config{}, acme, own, true); got != "" {
		t.Errorf("Caddy not reached: %q", got)
	}

	// The addresses tried: the admin API's host, trusted single proxies,
	// this host, then the name.
	c := config.Config{}
	c.Caddy.Admin = "http://10.0.0.7:2019"
	c.Auth.TrustedProxies = "10.212.0.3, 10.0.0.0/8"
	got := strings.Join((&Service{}).caddyAddrs(c, "silo.example.com"), ",")
	if got != "10.0.0.7:443,10.212.0.3:443,127.0.0.1:443,silo.example.com:443" {
		t.Errorf("addresses %s", got)
	}
}
