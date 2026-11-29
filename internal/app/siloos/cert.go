package siloos

import (
	"context"
	"net"
	"net/url"
	"strings"
	"time"

	"silo.agent/internal/caddy"
	"silo.agent/internal/config"
)

const (
	// certEvery is how often Caddy is asked which certificate it hands out.
	certEvery = time.Minute
	// certSettle is how long after a new configuration no certificate is
	// one still being made, not a failure.
	certSettle = time.Minute
)

// certOf is whose certificate Caddy hands out for the site's Host
// (ProxyStatus.cert): wanted, fallback, none, or "" when it cannot be told.
// Caddy's log says why Let's Encrypt failed; this is what lets Admin say
// that it did, since the admin API does not.
func (s *Service) certOf(ctx context.Context, cfg config.Config, site caddy.Site, root string, loaded bool) string {
	if site.Host == "" {
		return ""
	}
	key := site.Host + " " + site.Issuer
	s.mu.Lock()
	if loaded || s.certKey != key {
		s.certKey, s.cert, s.certAt, s.loadedAt = key, "", time.Time{}, time.Now()
	}
	if !s.certAt.IsZero() && time.Since(s.certAt) < certEvery {
		c := s.cert
		s.mu.Unlock()
		return c
	}
	loadedAt := s.loadedAt
	s.mu.Unlock()

	out := ""
	if served, ok := s.probe(ctx, cfg, site.Host, root); ok {
		switch {
		case served == caddy.ServedNone:
			if time.Since(loadedAt) >= certSettle {
				out = "none"
			}
		case site.Issuer == caddy.IssuerACME && served == caddy.ServedInternal:
			out = "fallback"
		default:
			out = "wanted"
		}
	}
	s.mu.Lock()
	if s.certKey == key {
		s.cert, s.certAt = out, time.Now()
	}
	s.mu.Unlock()
	return out
}

// probe asks the first of Caddy's addresses that takes a connection.
func (s *Service) probe(ctx context.Context, cfg config.Config, host, root string) (caddy.Served, bool) {
	for _, addr := range s.caddyAddrs(cfg, host) {
		if served, err := caddy.Probe(ctx, addr, host, root); err == nil {
			return served, true
		}
	}
	return "", false
}

// caddyAddrs are where Caddy's port 443 may be, most likely first: the host
// of an admin API on a port, each single address in auth.trusted_proxies
// (on SiloOS Caddy's own, 10.212.0.3), this host, then the name itself as a
// visitor reaches it.
func (s *Service) caddyAddrs(cfg config.Config, host string) []string {
	if s.caddyAt != nil {
		return s.caddyAt
	}
	var hosts []string
	if u, err := url.Parse(strings.TrimSpace(cfg.Caddy.Admin)); err == nil && u.Scheme == "http" && u.Hostname() != "" {
		hosts = append(hosts, u.Hostname())
	}
	for _, p := range cfg.TrustedProxies() {
		if p.IsSingleIP() {
			hosts = append(hosts, p.Addr().String())
		}
	}
	hosts = append(hosts, "127.0.0.1", host)
	var out []string
	seen := map[string]bool{}
	for _, h := range hosts {
		a := net.JoinHostPort(h, "443")
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out
}
