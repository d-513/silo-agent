package caddy

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"time"
)

// Served is whose certificate Caddy hands out for a name.
type Served string

const (
	// ServedNone: Caddy refused the handshake, so it has no certificate for
	// the name (Let's Encrypt failed and nothing stood in, or one is still
	// being made).
	ServedNone Served = "none"
	// ServedInternal: Caddy's own authority signed it.
	ServedInternal Served = "internal"
	// ServedOther: someone else did (Let's Encrypt).
	ServedOther Served = "other"
)

// Probe opens a TLS connection to Caddy at addr (host:port) naming name and
// says whose certificate came back; root is the PEM of Caddy's own
// authority. An error means Caddy was not reached, which says nothing about
// its certificates.
func Probe(ctx context.Context, addr, name, root string) (Served, error) {
	d := net.Dialer{Timeout: 3 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	// Whose certificate it is, not whether it is trusted: verified below.
	tc := tls.Client(conn, &tls.Config{ServerName: name, InsecureSkipVerify: true}) //nolint:gosec
	if err := tc.HandshakeContext(ctx); err != nil {
		// An alert from Caddy (its "internal error": no certificate) reads
		// as a remote error; anything else is the connection's own failing.
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "remote error" {
			return ServedNone, nil
		}
		return "", err
	}
	certs := tc.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return ServedNone, nil
	}
	roots := x509.NewCertPool()
	if root == "" || !roots.AppendCertsFromPEM([]byte(root)) {
		return ServedOther, nil
	}
	inter := x509.NewCertPool()
	for _, c := range certs[1:] {
		inter.AddCert(c)
	}
	if _, err := certs[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter}); err == nil {
		return ServedInternal, nil
	}
	return ServedOther, nil
}
