package siloos

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"silo.agent/internal/caddy"
)

// Let's Encrypt is asked for a name in two steps, because Caddy never asks
// again for a name it already holds a certificate for (certmagic skips a
// managed name, and from storage serves the newest certificate of any of
// the policy's issuers) until that certificate is due for renewal: a switch
// from Silo's own authority to Let's Encrypt, or a corrected DNS token,
// would otherwise change nothing for hours.
//
//  1. trying: whenever the Let's Encrypt settings change, the name is
//     dropped from Caddy for one load (which drops its certificate from
//     Caddy's memory), then loaded with Let's Encrypt as its only issuer, so
//     Caddy asks at once. The name has no certificate until it answers.
//  2. settled: once Let's Encrypt's certificate is served, or tryFor has
//     passed without one, Caddy's own authority goes back in as the second
//     issuer. Its certificates last caddy.FallbackLifetime and each renewal
//     asks Let's Encrypt first, so a name it could not certify yet is tried
//     again about every half hour.
//
// A control plane that starts while Caddy already runs the settled
// configuration keeps it: a restart is no change of settings.

// tryFor is how long Let's Encrypt has to certify a name before Caddy's own
// authority stands in: a DNS challenge takes a minute or two.
const tryFor = 3 * time.Minute

type acmeState struct {
	key     string
	trying  bool
	since   time.Time
	settled bool // Let's Encrypt's own certificate was seen
}

// acmeKey is what decides how Let's Encrypt is asked for site's names; ""
// when it is not asked at all.
func acmeKey(site caddy.Site) string {
	if site.Host == "" || site.Issuer != caddy.IssuerACME {
		return ""
	}
	raw, _ := json.Marshal([]any{site.Host, site.ContentHost, site.Email, site.DNS})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// planACME decides site.Fallback, and when the Let's Encrypt settings have
// changed drops the names from Caddy so that the next load asks for them.
// It answers the site to load and whether Let's Encrypt is being tried.
func (s *Service) planACME(ctx context.Context, admin *caddy.Admin, site caddy.Site, root func() string) (caddy.Site, bool, error) {
	key := acmeKey(site)
	s.mu.Lock()
	st := s.acme
	s.mu.Unlock()
	if key == "" {
		s.setACME(acmeState{})
		return site, false, nil
	}
	now := s.clock()
	if st.key != key {
		settled := site
		settled.Fallback = true
		cur, err := admin.Current(ctx)
		if st.key == "" && err == nil && caddy.Same(cur, caddy.Config(settled)) {
			// A restart of the control plane, not a change.
			st = acmeState{key: key}
		} else {
			bare := site
			bare.Host, bare.ContentHost = "", ""
			if err := admin.Load(ctx, caddy.Config(bare)); err != nil {
				return site, false, err
			}
			st = acmeState{key: key, trying: true, since: now}
		}
	}
	if st.trying {
		// Without the authority's root, its certificate cannot be told
		// from Let's Encrypt's.
		if r := root(); r == "" {
		} else if served, ok := s.probe(ctx, s.cfg(), site.Host, r); ok && served == caddy.ServedOther {
			st.trying, st.settled = false, true
		} else if now.Sub(st.since) >= tryFor {
			st.trying = false
		}
	}
	s.setACME(st)
	site.Fallback = !st.trying
	return site, st.trying, nil
}

func (s *Service) setACME(st acmeState) {
	s.mu.Lock()
	s.acme = st
	s.mu.Unlock()
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}
