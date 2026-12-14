package egress

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	utls "github.com/refraction-networking/utls"
)

// helloWith is the ClientHello of a client that takes curves and sends keys
// in shares.
func helloWith(t *testing.T, curves, shares []utls.CurveID) []byte {
	t.Helper()
	spec, err := utls.UTLSIdToSpec(utls.HelloFirefox_Auto)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range spec.Extensions {
		switch e := e.(type) {
		case *utls.SupportedCurvesExtension:
			e.Curves = curves
		case *utls.KeyShareExtension:
			e.KeyShares = nil
			for _, g := range shares {
				k := utls.KeyShare{Group: g}
				if !groupKeyed(g) {
					k.Data = bytes.Repeat([]byte{7}, 56)
				}
				e.KeyShares = append(e.KeyShares, k)
			}
		}
	}
	cli, srv := net.Pipe()
	defer cli.Close()
	defer srv.Close()
	go func() {
		u := utls.UClient(cli, &utls.Config{ServerName: "origin.test", InsecureSkipVerify: true}, utls.HelloCustom)
		if u.ApplyPreset(&spec) == nil {
			_ = u.Handshake()
		}
		cli.Close()
	}()
	raw, _, err := readClientHello(srv)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// resumingHello is the ClientHello of a client that resumes a session: it
// carries a pre-shared key.
func resumingHello(t *testing.T, ca *CA) []byte {
	t.Helper()
	cache := tls.NewLRUClientSessionCache(1)
	cfg := &tls.Config{GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) { return ca.Cert(h.ServerName, time.Now()) }}
	var raw []byte
	for range 2 {
		cli, srv := net.Pipe()
		go func() {
			defer cli.Close()
			tc := tls.Client(cli, &tls.Config{ServerName: "origin.test", RootCAs: ca.Pool(), ClientSessionCache: cache})
			_, _ = tc.Read(make([]byte, 1))
		}()
		var err error
		if raw, _, err = readClientHello(srv); err != nil {
			t.Fatal(err)
		}
		tc := tls.Server(&prefixConn{Conn: srv, r: io.MultiReader(bytes.NewReader(raw), srv)}, cfg)
		_ = tc.SetDeadline(time.Now().Add(5 * time.Second))
		if _, err := tc.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		tc.Close()
	}
	return raw
}

// Which key an origin takes is its choice, and a client that sent another one
// is asked again. The mirrored hello is carried through all of it: with two
// keys sent, in a resumed session, for a post-quantum key nobody sent. Each of
// these failed every time, and was made up for by a second connection with a
// hello that was nobody's: slower, and told from the first by the origin.
func TestTheOriginChoosesTheKey(t *testing.T) {
	const x448 = utls.CurveID(0x1e)
	a := testApply(t)
	ca, _ := LoadCA(a.CaCert, a.CaKey)
	all := []utls.CurveID{utls.X25519MLKEM768, utls.X25519, utls.CurveP256, utls.CurveP384}
	gnu := []utls.CurveID{utls.CurveP256, utls.CurveP384, utls.CurveP521, utls.X25519, x448}
	for _, tc := range []struct {
		name  string
		hello []byte
		takes tls.CurveID
		first int // connections it takes to reach the origin the first time
	}{
		{"two keys, the first", helloWith(t, gnu, []utls.CurveID{utls.CurveP256, utls.X25519}), tls.CurveP256, 1},
		{"two keys, the second", helloWith(t, gnu, []utls.CurveID{utls.CurveP256, utls.X25519}), tls.X25519, 1},
		{"two keys, neither", helloWith(t, gnu, []utls.CurveID{utls.CurveP256, utls.X25519}), tls.CurveP521, 1},
		{"a post-quantum key not sent", helloWith(t, all, []utls.CurveID{utls.X25519}), tls.X25519MLKEM768, 2},
		{"a browser's", helloWith(t, all, []utls.CurveID{utls.X25519MLKEM768, utls.X25519}), tls.X25519MLKEM768, 1},
		{"a browser's, another", helloWith(t, all, []utls.CurveID{utls.X25519MLKEM768, utls.X25519}), tls.CurveP384, 1},
		{"a key nobody here can make", helloWith(t, gnu, []utls.CurveID{x448}), tls.X25519, 1},
		{"a resumed session", resumingHello(t, ca), tls.CurveP384, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			var mu sync.Mutex
			var suites [][]uint16
			var resumed []bool
			cfg := &tls.Config{CurvePreferences: []tls.CurveID{tc.takes}, GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
				return ca.Cert(h.ServerName, time.Now())
			}}
			conns := 0
			go func() {
				for {
					c, err := ln.Accept()
					if err != nil {
						return
					}
					mu.Lock()
					conns++
					mu.Unlock()
					go func() {
						defer c.Close()
						raw, _, err := readClientHello(c)
						if err != nil {
							return
						}
						s := tls.Server(&prefixConn{Conn: c, r: io.MultiReader(bytes.NewReader(raw), c)}, cfg)
						if s.Handshake() != nil {
							return
						}
						mu.Lock()
						suites = append(suites, suitesOf(raw))
						resumed = append(resumed, s.ConnectionState().DidResume)
						mu.Unlock()
						_, _ = s.Write([]byte("x"))
						_, _ = s.Read(make([]byte, 1))
					}()
				}
			}()
			p, _, box := testProxyWith(t, ln, a)
			p.Roots = ca.Pool()
			const rounds = 3
			for i := range rounds {
				u, _, err := p.dialOrigin(context.Background(), p.Guard(), box, "origin.test", 443, true, tc.hello, "")
				if err != nil {
					t.Fatal(err)
				}
				// The origin's ticket comes with its first byte.
				_ = u.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
				if _, err := u.br.ReadByte(); err != nil {
					t.Fatal(err)
				}
				mu.Lock()
				if want := tc.first + i; conns != want {
					t.Errorf("after %d tries the origin was dialed %d times, want %d", i+1, conns, want)
				}
				mu.Unlock()
				u.Close()
			}
			mu.Lock()
			defer mu.Unlock()
			for i, got := range suites {
				if !slices.Equal(got, suitesOf(tc.hello)) {
					t.Errorf("connection %d came with a hello that is not the client's", i)
				}
			}
			if tc.name == "a resumed session" && !slices.Equal(resumed, []bool{false, true, true}) {
				t.Errorf("sessions resumed: %v", resumed)
			}
		})
	}
}

// suitesOf are the cipher suites a hello offers, less the ones that are there
// to keep servers honest.
func suitesOf(raw []byte) []uint16 {
	var out []uint16
	b := helloBody(raw)
	p := 2 + 32
	p += 1 + int(b[p])
	n := int(b[p])<<8 | int(b[p+1])
	for q := p + 2; q < p+2+n; q += 2 {
		if v := uint16(b[q])<<8 | uint16(b[q+1]); !groupGrease(utls.CurveID(v)) {
			out = append(out, v)
		}
	}
	return out
}
