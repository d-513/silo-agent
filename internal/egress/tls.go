package egress

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	utls "github.com/refraction-networking/utls"
)

// TLS record and handshake types we read off the wire.
const (
	recordHandshake    = 0x16
	handshakeHello     = 0x01
	extServerName      = 0x0000
	maxClientHelloSize = 1 << 16
)

// readClientHello reads TLS records from r until a whole ClientHello is
// buffered. It returns every byte it read (so the caller can replay them to the
// real handshake) and the SNI the hello carries.
func readClientHello(r io.Reader) (raw []byte, sni string, err error) {
	var hs []byte
	for {
		var hdr [5]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return nil, "", err
		}
		if hdr[0] != recordHandshake {
			return nil, "", fmt.Errorf("not a TLS handshake (record type %d)", hdr[0])
		}
		n := int(binary.BigEndian.Uint16(hdr[3:5]))
		if n <= 0 || n > maxClientHelloSize {
			return nil, "", errors.New("bad TLS record length")
		}
		rec := make([]byte, n)
		if _, err := io.ReadFull(r, rec); err != nil {
			return nil, "", err
		}
		raw = append(raw, hdr[:]...)
		raw = append(raw, rec...)
		hs = append(hs, rec...)
		if len(hs) > maxClientHelloSize {
			return nil, "", errors.New("the TLS hello is too large")
		}
		if len(hs) < 4 {
			continue
		}
		if hs[0] != handshakeHello {
			return nil, "", errors.New("not a ClientHello")
		}
		hlen := int(hs[1])<<16 | int(hs[2])<<8 | int(hs[3])
		if hlen > maxClientHelloSize {
			return nil, "", errors.New("the TLS hello is too large")
		}
		if len(hs) >= 4+hlen {
			return raw, sniFromClientHello(hs[4 : 4+hlen]), nil
		}
	}
}

// sniFromClientHello reads the server_name extension out of a ClientHello body.
func sniFromClientHello(b []byte) string {
	sni := ""
	eachExtension(b, func(et uint16, d []byte) {
		if et == extServerName && len(d) >= 5 {
			if nl := int(binary.BigEndian.Uint16(d[3:])); 5+nl <= len(d) {
				sni = string(d[5 : 5+nl])
			}
		}
	})
	return sni
}

// extALPN is the ALPN extension's type.
const extALPN = 0x0010

// alpnFromClientHello reads the protocols a ClientHello body offers, in its
// order.
func alpnFromClientHello(b []byte) []string {
	var out []string
	eachExtension(b, func(et uint16, d []byte) {
		if et != extALPN || len(d) < 2 {
			return
		}
		d = d[2:]
		for len(d) > 0 {
			n := int(d[0])
			if 1+n > len(d) {
				return
			}
			out = append(out, string(d[1:1+n]))
			d = d[1+n:]
		}
	})
	return out
}

// helloBody is the ClientHello message body inside raw (the records as read).
func helloBody(raw []byte) []byte {
	var hs []byte
	for len(raw) >= 5 {
		n := int(binary.BigEndian.Uint16(raw[3:5]))
		if 5+n > len(raw) {
			break
		}
		hs = append(hs, raw[5:5+n]...)
		raw = raw[5+n:]
	}
	if len(hs) < 4 || hs[0] != handshakeHello {
		return nil
	}
	hlen := int(hs[1])<<16 | int(hs[2])<<8 | int(hs[3])
	if 4+hlen > len(hs) {
		return nil
	}
	return hs[4 : 4+hlen]
}

// eachExtension calls f for every extension of a ClientHello body.
func eachExtension(b []byte, f func(et uint16, data []byte)) {
	p := 2 + 32
	if p >= len(b) {
		return
	}
	p += 1 + int(b[p])
	if p+2 > len(b) {
		return
	}
	p += 2 + int(binary.BigEndian.Uint16(b[p:]))
	if p >= len(b) {
		return
	}
	p += 1 + int(b[p])
	if p+2 > len(b) {
		return
	}
	extLen := int(binary.BigEndian.Uint16(b[p:]))
	p += 2
	end := min(p+extLen, len(b))
	for p+4 <= end {
		et := binary.BigEndian.Uint16(b[p:])
		el := int(binary.BigEndian.Uint16(b[p+2:]))
		p += 4
		if p+el > end {
			return
		}
		f(et, b[p:p+el])
		p += el
	}
}

// mirrorSpec turns the client's ClientHello into the spec the gateway sends
// upstream: the client's own hello, extension for extension and in its order,
// with fresh keys and randoms. ALPN and ALPS stay as the client offered them,
// because the gateway relays whichever protocol the origin picks (see
// Proxy.mitm). A pre-shared key becomes a real one from the client's own
// session cache (the box's ticket is the gateway's and means nothing to the
// origin), left out while there is none (Config.OmitEmptyPsk in dialTLS).
//
// only, when set, narrows ALPN to that one protocol and drops ALPS when it is
// not h2: a connection whose box side already settled on HTTP/1.1 makes its
// later origin connections the same way.
//
// It answers nil when utls cannot read the hello even taking unknown
// extensions as they are; the caller then sends a plain Go hello, never a
// browser's it did not see.
func mirrorSpec(raw []byte, only string) *utls.ClientHelloSpec {
	spec, err := (&utls.Fingerprinter{AllowBluntMimicry: true, RealPSKResumption: true}).RawClientHello(raw)
	if err != nil || spec == nil {
		return nil
	}
	exts := make([]utls.TLSExtension, 0, len(spec.Extensions))
	for _, e := range spec.Extensions {
		switch e.(type) {
		case *utls.ALPNExtension:
			if only != "" {
				exts = append(exts, &utls.ALPNExtension{AlpnProtocols: []string{only}})
				continue
			}
		case *utls.ApplicationSettingsExtension, *utls.ApplicationSettingsExtensionNew:
			if only != "" && only != "h2" {
				continue
			}
		}
		exts = append(exts, e)
	}
	spec.Extensions = exts
	return spec
}

// originHello is what a TLS connection to an origin is made with: the client's
// hello (nil when it came over plain HTTP, or could not be read), the
// protocol to narrow ALPN to, and what the client's connections left behind.
type originHello struct {
	hello []byte
	only  string
	// memory is what the client's connections before this one left.
	memory *tlsMemory
	// verify checks the certificate the origin shows.
	verify func(utls.ConnectionState) error
	// plain sends Go's own hello in place of the client's: what is left when
	// the mirrored one could not be carried through.
	plain bool
}

// dialTLS opens a TLS connection to host that mirrors the client's hello.
//
// The origin's certificate is checked by o.verify, which is called for every
// handshake, a resumed one too; InsecureSkipVerify only takes the library's
// own check out of its way. Skipping the check would hand the real value of
// every surrogate to whoever answers on the way.
//
// The spec is built for this handshake and never kept: applying one writes
// the handshake's public keys into its key_share extension, and utls makes no
// private key for a share that already has data, so a reused spec fails every
// handshake after the first with "local error: tls: internal error".
//
// It answers the protocol the origin chose: h2, http/1.1, or "" (none, which
// is HTTP/1.1). Anything else is not something the gateway relays.
func dialTLS(ctx context.Context, conn net.Conn, host string, o originHello) (*utls.UConn, string, error) {
	if o.verify == nil {
		return nil, "", errors.New("x509: nothing to check the site's certificate with")
	}
	// A hello with no pre-shared key resumes nothing, even when the cache
	// holds a ticket for the origin: the client would not have resumed.
	// (utls panics here otherwise.) A hello with one whose origin ticket the
	// cache lacks (the box resumed with the gateway, not with the origin)
	// leaves the extension out and makes a full handshake, as a browser
	// with no ticket does. It must be the Config's flag: utls copies it onto
	// the extension, so one set on the extension alone is overwritten and
	// every such handshake fails "empty psk detected".
	cfg := &utls.Config{ServerName: host, InsecureSkipVerify: true, VerifyConnection: o.verify,
		PreferSkipResumptionOnNilExtension: true, OmitEmptyPsk: true}
	if o.memory != nil {
		cfg.ClientSessionCache = o.memory
	}
	var spec *utls.ClientHelloSpec
	if o.hello != nil && !o.plain {
		spec = mirrorSpec(o.hello, o.only)
	}
	if spec != nil && !fitShares(spec, o.memory.group(host)) {
		spec = nil
	}
	words := &firstWords{Conn: conn}
	conn = words
	var uconn *utls.UConn
	if spec != nil {
		uconn = utls.UClient(conn, cfg, utls.HelloCustom)
		if err := uconn.ApplyPreset(spec); err != nil {
			spec = nil
		} else {
			uconn.SetSNI(host)
		}
	}
	if spec == nil {
		// A hello utls cannot read, or none: Go's own, honestly, offering
		// what the client offered.
		switch {
		case o.only != "":
			cfg.NextProtos = []string{o.only}
		case o.hello != nil:
			cfg.NextProtos = alpnFromClientHello(helloBody(o.hello))
		default:
			cfg.NextProtos = []string{"http/1.1"}
		}
		uconn = utls.UClient(conn, cfg, utls.HelloGolang)
	}
	err := uconn.HandshakeContext(ctx)
	if g := askedGroup(words.said); g != 0 {
		// The next hello offers it at once.
		o.memory.asked(host, g)
	}
	words.said, words.done = nil, true
	if err != nil {
		return nil, "", err
	}
	p := uconn.ConnectionState().NegotiatedProtocol
	if p != "" && p != "http/1.1" && p != "h2" {
		return nil, "", fmt.Errorf("the origin chose %s", p)
	}
	return uconn, p, nil
}

// serverTLSConfig serves the box a certificate minted for the SNI it asked
// for, offering only proto: what the origin chose from the box's own list, so
// the box speaks to the gateway what it would have spoken to the origin. ""
// offers no ALPN, which is HTTP/1.1. A client that names nobody in its hello
// (one that connected to an address) is served a certificate for host.
func serverTLSConfig(ca *CA, proto, host string) *tls.Config {
	var next []string
	if proto != "" {
		next = []string{proto}
	}
	return &tls.Config{
		NextProtos: next,
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			if sni := NormHost(hello.ServerName); sni != "" {
				return ca.Cert(sni, time.Now())
			}
			return ca.Cert(host, time.Now())
		},
	}
}
