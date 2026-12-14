package egress

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	utls "github.com/refraction-networking/utls"
)

const (
	// issuerTimeout bounds one fetch of a missing certificate, and
	// issuerSize what it may be.
	issuerTimeout = 5 * time.Second
	issuerSize    = 64 << 10
	// issuerDepth is how many certificates a chain may lack.
	issuerDepth = 3
	// issuerKept and issuerMissed are how long a certificate fetched, and one
	// that could not be, are gone by.
	issuerKept   = 24 * time.Hour
	issuerMissed = 5 * time.Minute
	issuersMax   = 1024
)

// issuers is the certificates sites forgot to send. A server is meant to send
// its whole chain and a good many send only their own certificate: a browser
// then fetches the missing one from where the certificate says it is (AIA) and
// the site works, so nobody tells its owner. Go's verifier does not, and to
// the box every such site would be broken by the filter.
type issuers struct {
	mu   sync.Mutex
	got  map[string]issuer
	busy map[string]chan struct{}
}

type issuer struct {
	cert  *x509.Certificate
	until time.Time
}

// refusedHere is a fetch the filter turned down for the client that wanted the
// certificate: no news of it for anybody else.
type refusedHere struct{ why string }

func (e *refusedHere) Error() string { return "egress: " + e.why }

// find is the certificate at url, fetched with fetch once for everyone who
// wants it.
func (s *issuers) find(ctx context.Context, url string, fetch func(ctx context.Context, url string) (*x509.Certificate, error)) *x509.Certificate {
	for {
		s.mu.Lock()
		if i, ok := s.got[url]; ok && time.Now().Before(i.until) {
			s.mu.Unlock()
			return i.cert
		}
		if wait := s.busy[url]; wait != nil {
			s.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil
			}
		}
		done := make(chan struct{})
		if s.busy == nil {
			s.busy = map[string]chan struct{}{}
		}
		s.busy[url] = done
		s.mu.Unlock()

		// Not cut short by the one who asked leaving: the answer is
		// everybody's.
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), issuerTimeout)
		cert, err := fetch(fctx, url)
		cancel()
		keep := issuerKept
		if err != nil {
			cert, keep = nil, issuerMissed
		}
		s.mu.Lock()
		if s.got == nil || len(s.got) >= issuersMax {
			s.got = map[string]issuer{}
		}
		var refused *refusedHere
		if !errors.As(err, &refused) {
			s.got[url] = issuer{cert: cert, until: time.Now().Add(keep)}
		}
		delete(s.busy, url)
		s.mu.Unlock()
		close(done)
		return cert
	}
}

// verifyOrigin checks the certificate an origin showed for host, on a new
// session and on a resumed one alike. The box only ever sees the gateway's
// certificate, so this is the one place the origin is checked at all.
func verifyOrigin(cs utls.ConnectionState, host string, roots *x509.CertPool, missing func(url string) *x509.Certificate) error {
	certs := cs.PeerCertificates
	if len(certs) == 0 {
		return errors.New("x509: the site showed no certificate")
	}
	opts := x509.VerifyOptions{DNSName: host, Roots: roots, Intermediates: x509.NewCertPool()}
	for _, c := range certs[1:] {
		opts.Intermediates.AddCert(c)
	}
	_, err := certs[0].Verify(opts)
	var unknown x509.UnknownAuthorityError
	if err == nil || !errors.As(err, &unknown) || missing == nil {
		return err
	}
	for range issuerDepth {
		top := topOf(certs)
		if bytes.Equal(top.RawIssuer, top.RawSubject) {
			// It ends at an authority, only not at one anybody trusts.
			return err
		}
		var next *x509.Certificate
		for _, u := range top.IssuingCertificateURL {
			// Plain HTTP only, as browsers have it: a certificate vouches for
			// itself, and https here could need this very fetch.
			if !strings.HasPrefix(strings.ToLower(u), "http://") {
				continue
			}
			if c := missing(u); c != nil && bytes.Equal(c.RawSubject, top.RawIssuer) {
				next = c
				break
			}
		}
		if next == nil {
			return err
		}
		certs = append(certs, next)
		opts.Intermediates.AddCert(next)
		if _, again := certs[0].Verify(opts); again == nil {
			return nil
		}
	}
	return err
}

// topOf follows the chain up from the site's own certificate as far as certs
// go.
func topOf(certs []*x509.Certificate) *x509.Certificate {
	cur := certs[0]
	for range certs {
		var up *x509.Certificate
		for _, c := range certs {
			if c != cur && bytes.Equal(c.RawSubject, cur.RawIssuer) && !bytes.Equal(c.Raw, cur.Raw) {
				up = c
				break
			}
		}
		if up == nil {
			return cur
		}
		cur = up
	}
	return cur
}

// missingIssuer fetches a certificate a chain lacks, judged and dialed as
// anything a client asks for: the address comes out of a stranger's
// certificate.
func (p *Proxy) missingIssuer(ctx context.Context, g *Guard, c *Client) func(url string) *x509.Certificate {
	return func(url string) *x509.Certificate {
		return p.issuers.find(ctx, url, func(ctx context.Context, url string) (*x509.Certificate, error) {
			tr := &http.Transport{
				DisableKeepAlives: true,
				DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
					host, port := hostPort(addr, 80)
					if v := g.CheckHost(ctx, c, host, port, "http"); v.Block {
						return nil, &refusedHere{v.Detail}
					}
					conn, err := p.dial(ctx, g, c, network, addr)
					var ra *refusedAddr
					if errors.As(err, &ra) {
						err = &refusedHere{err.Error()}
					}
					return conn, err
				},
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				return nil, err
			}
			resp, err := (&http.Client{Transport: tr}).Do(req)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return nil, errors.New(resp.Status)
			}
			b, err := io.ReadAll(io.LimitReader(resp.Body, issuerSize))
			if err != nil {
				return nil, err
			}
			if blk, _ := pem.Decode(b); blk != nil {
				b = blk.Bytes
			}
			return x509.ParseCertificate(b)
		})
	}
}
