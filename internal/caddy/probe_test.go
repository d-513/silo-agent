package caddy

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

// authority is a root and a leaf for name signed by it.
func authority(t *testing.T, name string) (rootPEM string, leaf tls.Certificate) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test Local Authority"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(der)
	lkey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ltmpl := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	lder, err := x509.CreateCertificate(rand.Reader, ltmpl, ca, &lkey.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), tls.Certificate{Certificate: [][]byte{lder}, PrivateKey: lkey}
}

// serve answers TLS on a local port with get's certificate.
func serve(t *testing.T, get func(*tls.ClientHelloInfo) (*tls.Certificate, error)) string {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{GetCertificate: get})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = c.(*tls.Conn).Handshake(); c.Close() }()
		}
	}()
	return ln.Addr().String()
}

// Probe tells Caddy's own certificate from another's, and a refused
// handshake (Caddy has none) from a Caddy that is not there.
func TestProbe(t *testing.T) {
	ctx := context.Background()
	root, leaf := authority(t, "silo.example.com")
	other, _ := authority(t, "silo.example.com")
	addr := serve(t, func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &leaf, nil })
	if got, err := Probe(ctx, addr, "silo.example.com", root); err != nil || got != ServedInternal {
		t.Errorf("own authority: %q %v", got, err)
	}
	if got, err := Probe(ctx, addr, "silo.example.com", other); err != nil || got != ServedOther {
		t.Errorf("another authority: %q %v", got, err)
	}
	none := serve(t, func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return nil, errors.New("no certificate") })
	if got, err := Probe(ctx, none, "silo.example.com", root); err != nil || got != ServedNone {
		t.Errorf("refused: %q %v", got, err)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	gone := ln.Addr().String()
	ln.Close()
	if _, err := Probe(ctx, gone, "silo.example.com", root); err == nil {
		t.Error("nothing listening, yet an answer")
	}
}

// The down page has no placeholder but the status code, which Caddy would
// fill in: a { in its CSS or script must not name one.
func TestDownPageHasOnlyTheStatusPlaceholder(t *testing.T) {
	for _, known := range []string{"{http.", "{env.", "{file.", "{system.", "{time.", "{vars."} {
		if n := strings.Count(downPage, known); known == "{http." && n != 1 || known != "{http." && n != 0 {
			t.Errorf("%s appears %d times", known, n)
		}
	}
	if !strings.Contains(downPage, DownHeader) {
		t.Errorf("the page does not look for %s", DownHeader)
	}
}
