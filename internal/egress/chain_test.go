package egress

import (
	"bufio"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// issue makes a certificate for tmpl signed by parent (nil: by itself).
func issue(t *testing.T, tmpl, parent *x509.Certificate, parentKey crypto.Signer) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl.SerialNumber = big.NewInt(time.Now().UnixNano())
	tmpl.NotBefore, tmpl.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	if parent == nil {
		parent, parentKey = tmpl, key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c, key
}

// A good many servers send their own certificate and forget the one between it
// and the authority. Browsers fetch it from where the certificate says it is,
// so to its owner the site works; behind the filter it was a 502 on every
// page. One nobody vouches for is still refused, fetched or not.
func TestAnIncompleteChainIsCompleted(t *testing.T) {
	ca := func(cn string) *x509.Certificate {
		return &x509.Certificate{Subject: pkix.Name{CommonName: cn}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	}
	for _, tc := range []struct {
		name  string
		trust bool
		want  int
	}{{"trusted", true, 200}, {"not trusted", false, 502}} {
		root, rootKey := issue(t, ca("Root "+tc.name), nil, nil)
		inter, interKey := issue(t, ca("Between "+tc.name), root, rootKey)
		leaf, leafKey := issue(t, &x509.Certificate{Subject: pkix.Name{CommonName: "origin.test"}, DNSNames: []string{"origin.test"},
			IssuingCertificateURL: []string{"http://aia.test/between.crt"}}, inter, interKey)
		var fetched atomic.Int32
		aia := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fetched.Add(1)
			_, _ = w.Write(inter.Raw)
		}))
		defer aia.Close()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		cfg := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leaf.Raw}, PrivateKey: leafKey}}}
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func() { defer c.Close(); serveHeads(tls.Server(c, cfg), make(chan string, 8)) }()
			}
		}()
		p, s, _ := testProxyWith(t, ln, testApply(t))
		p.Roots = x509.NewCertPool()
		if tc.trust {
			p.Roots.AddCert(root)
		}
		p.Dial = func(_ context.Context, _, addr string) (net.Conn, error) {
			if strings.HasPrefix(addr, "aia.test:") {
				return net.Dial("tcp", aia.Listener.Addr().String())
			}
			return net.Dial("tcp", ln.Addr().String())
		}
		gw := serveProxy(t, p, ModeTLS)
		for range 3 {
			c := tlsVia(t, gw, "origin.test", s.ca)
			_, _ = io.WriteString(c, getRoot)
			resp, err := http.ReadResponse(bufio.NewReader(c), nil)
			if err != nil || resp.StatusCode != tc.want {
				t.Fatalf("%s: %+v, %v", tc.name, resp, err)
			}
			c.Close()
		}
		if fetched.Load() != 1 {
			t.Errorf("%s: the missing certificate was fetched %d times, want once", tc.name, fetched.Load())
		}
	}
}

// A connection dropped halfway through its handshake has carried nothing yet,
// so it is made again and nobody hears of it. An origin that always drops it
// is named.
func TestADroppedHandshakeIsMadeAgain(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	for _, tc := range []struct {
		name  string
		drops int32
		want  int
	}{{"once", 1, 200}, {"always", 1 << 30, 502}} {
		origin, _, _ := keptOrigin(t, ca)
		var n atomic.Int32
		p, _, _ := testProxyWith(t, origin, a)
		p.Roots = ca.Pool()
		p.Dial = func(context.Context, string, string) (net.Conn, error) {
			if n.Add(1) > tc.drops {
				return net.Dial("tcp", origin.Addr().String())
			}
			// Gone as soon as it has read the hello.
			c, o := net.Pipe()
			go func() { _, _ = o.Read(make([]byte, 64)); o.Close() }()
			return c, nil
		}
		c := tlsVia(t, serveProxy(t, p, ModeTLS), "origin.test", ca)
		_, _ = io.WriteString(c, getRoot)
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil || resp.StatusCode != tc.want {
			t.Fatalf("%s: %+v, %v", tc.name, resp, err)
		}
	}
}

// A name past what a common name may hold (a bucket's, a video server's) is
// certified by its alternative name alone.
func TestALongNameIsCertified(t *testing.T) {
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	host := strings.Repeat("bucket-", 8) + "x.s3.eu-central-1.example"
	crt, err := ca.Cert(host, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if cn := crt.Leaf.Subject.CommonName; cn != "" {
		t.Errorf("common name %q of %d characters", cn, len(cn))
	}
	if _, err := crt.Leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: ca.Pool()}); err != nil {
		t.Error(err)
	}
}

// What one Bot may not fetch is no news about the certificate: the next one
// that needs it has it fetched.
func TestARefusedFetchIsNobodyElses(t *testing.T) {
	cert, _ := issue(t, &x509.Certificate{Subject: pkix.Name{CommonName: "Between"}}, nil, nil)
	var s issuers
	const url = "http://aia.test/between.crt"
	n := 0
	fetch := func(c *x509.Certificate, err error) func(context.Context, string) (*x509.Certificate, error) {
		return func(context.Context, string) (*x509.Certificate, error) { n++; return c, err }
	}
	if got := s.find(context.Background(), url, fetch(nil, &refusedHere{"it is blocked"})); got != nil {
		t.Fatal("a certificate out of nowhere")
	}
	if got := s.find(context.Background(), url, fetch(cert, nil)); got != cert {
		t.Fatal("the next one went by the refusal")
	}
	if got := s.find(context.Background(), url, fetch(nil, nil)); got != cert || n != 2 {
		t.Fatalf("it was not kept: %v after %d fetches", got, n)
	}
}
