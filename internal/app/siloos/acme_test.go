package siloos

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/config"
)

// selfSigned is a certificate for name that is its own root.
func selfSigned(t *testing.T, name string) (tls.Certificate, string) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// fakeCaddy is Caddy's admin API (the configuration it runs, every load) and
// its port 443 (whatever certificate the test hands out, or none).
type fakeCaddy struct {
	mu      sync.Mutex
	running []byte
	loads   []string
	serve   *tls.Certificate
	root    string
	admin   *httptest.Server
	tls     *httptest.Server
}

func newFakeCaddy(t *testing.T) *fakeCaddy {
	f := &fakeCaddy{}
	f.admin = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/config/":
			if f.running == nil {
				w.Write([]byte("null"))
				return
			}
			w.Write(f.running)
		case r.URL.Path == "/load":
			f.running, _ = io.ReadAll(r.Body)
			f.loads = append(f.loads, string(f.running))
		case r.URL.Path == "/pki/ca/local":
			json.NewEncoder(w).Encode(map[string]string{"root_certificate": f.root})
		default:
			http.NotFound(w, r)
		}
	}))
	f.tls = httptest.NewUnstartedServer(http.NotFoundHandler())
	f.tls.TLS = &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.serve == nil {
			return nil, errors.New("no certificate")
		}
		return f.serve, nil
	}}
	f.tls.StartTLS()
	t.Cleanup(func() { f.admin.Close(); f.tls.Close() })
	return f
}

func (f *fakeCaddy) took() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.loads
	f.loads = nil
	return out
}

func (f *fakeCaddy) hand(c *tls.Certificate) {
	f.mu.Lock()
	f.serve = c
	f.mu.Unlock()
}

// A change of the Let's Encrypt settings is tried at once, even while Caddy
// holds a certificate of its own authority for the name: the name is
// dropped for one load, then Let's Encrypt is its only issuer. The fallback
// goes back in when Let's Encrypt answers or tryFor passes, and a control
// plane restarting over that configuration does not try again.
func TestLetsEncryptIsAskedWhenItsSettingsChange(t *testing.T) {
	f := newFakeCaddy(t)
	own, ownRoot := selfSigned(t, "silo.example.com")
	public, _ := selfSigned(t, "silo.example.com")
	f.root = ownRoot
	f.hand(&own) // what internal mode left behind

	cfg := config.Config{PublicURL: "https://silo.example.com"}
	cfg.Caddy.Admin = f.admin.URL
	cfg.Caddy.Mode = "acme"
	cfg.Caddy.Upstream = "silo:8080"
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	newService := func() *Service {
		return &Service{cfg: func() config.Config { return cfg }, proxy: &v1.ProxyStatus{}, caddyAt: []string{strings.TrimPrefix(f.tls.URL, "https://")}, now: func() time.Time { return now }}
	}
	s := newService()
	ctx := context.Background()

	s.SyncProxy(ctx)
	loads := f.took()
	if len(loads) != 2 || strings.Contains(loads[0], "silo.example.com") || strings.Contains(loads[1], `"module":"internal"`) {
		t.Fatalf("not dropped then asked alone:\n%s", strings.Join(loads, "\n"))
	}
	if st := s.ProxyStatus(); st.GetCert() != "trying" || st.GetState() != "ok" {
		t.Fatalf("status while trying: %+v", st)
	}

	// Still Caddy's own certificate after tryFor: the fallback goes back in.
	now = now.Add(tryFor)
	s.SyncProxy(ctx)
	if loads := f.took(); len(loads) != 1 || !strings.Contains(loads[0], `"lifetime":"30m","module":"internal"`) {
		t.Fatalf("fallback not back:\n%s", strings.Join(loads, "\n"))
	}

	// A restart over the settled configuration is no change: nothing is
	// dropped, nothing tried.
	s = newService()
	s.SyncProxy(ctx)
	if loads := f.took(); len(loads) != 0 {
		t.Fatalf("a restart tried again:\n%s", strings.Join(loads, "\n"))
	}

	// A new DNS token is a change: tried again, and Let's Encrypt answering
	// settles it at once.
	cfg.Caddy.DNSProvider = "cloudflare"
	cfg.Caddy.DNS = map[string]map[string]string{"cloudflare": {"api_token": "tok"}}
	s.SyncProxy(ctx)
	if loads := f.took(); len(loads) != 2 {
		t.Fatalf("a new token was not tried: %d loads", len(loads))
	}
	f.hand(&public)
	s.SyncProxy(ctx)
	if loads := f.took(); len(loads) != 1 || !strings.Contains(loads[0], `"module":"internal"`) {
		t.Fatalf("not settled when Let's Encrypt answered:\n%s", strings.Join(loads, "\n"))
	}
	if c := s.ProxyStatus().GetCert(); c == "trying" {
		t.Fatalf("still trying after Let's Encrypt answered")
	}

	// Caddy's own authority for the name: nothing to try.
	cfg.Caddy.Mode = "internal"
	s.SyncProxy(ctx)
	if loads := f.took(); len(loads) != 1 || strings.Contains(loads[0], `"module":"acme"`) {
		t.Fatalf("internal: %v", loads)
	}
}
