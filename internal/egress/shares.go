package egress

import (
	"bytes"
	"encoding/binary"
	"net"
	"slices"
	"sync"

	utls "github.com/refraction-networking/utls"
)

// The keys a mirrored hello carries. A hello names the groups its client can
// agree a key in and sends a key for one or two of them; an origin that wants
// another asks for it (a HelloRetryRequest). Everything in the mirrored hello
// is the client's but these keys, which are the gateway's own, and the library
// that makes them has three limits a client does not have:
//
//   - it keeps one ordinary key, though a client may send two (GnuTLS, so git
//     and wget, sends P-256 and X25519) and the origin may take either;
//   - it cannot be asked for another key in a hello that resumes a session;
//   - it cannot be asked for a post-quantum key it did not send.
//
// Each was a handshake that failed every time for that origin, so the keys are
// chosen to stay inside them: one ordinary key, and the one the origin asked
// for the last time, which spares the question too.

// groupGrease reports a group that is there to keep servers honest (RFC 8701).
func groupGrease(g utls.CurveID) bool { return g&0x0f0f == 0x0a0a && byte(g) == byte(g>>8) }

// groupPlain reports an ordinary group the library can make a key in.
func groupPlain(g utls.CurveID) bool {
	return g == utls.X25519 || g == utls.CurveP256 || g == utls.CurveP384 || g == utls.CurveP521
}

// groupKeyed reports any group the library can make a key in.
func groupKeyed(g utls.CurveID) bool { return groupPlain(g) || g == utls.X25519MLKEM768 }

// fitShares makes the spec's keys ones the handshake can be carried through
// with; asked is the group the origin asked for before (0: none). It reports
// false for a hello that offers no group the library knows.
func fitShares(spec *utls.ClientHelloSpec, asked utls.CurveID) bool {
	var offered []utls.CurveID
	var ks *utls.KeyShareExtension
	for _, e := range spec.Extensions {
		switch e := e.(type) {
		case *utls.SupportedCurvesExtension:
			offered = e.Curves
		case *utls.KeyShareExtension:
			ks = e
		}
	}
	if ks == nil || len(ks.KeyShares) == 0 {
		return true
	}
	if !groupKeyed(asked) || !slices.Contains(offered, asked) {
		asked = 0
	}
	sent := func(g utls.CurveID) bool {
		return slices.ContainsFunc(ks.KeyShares, func(k utls.KeyShare) bool { return k.Group == g })
	}
	// The one ordinary key: what the origin asked for, else X25519 when the
	// client sent one, which most origins prefer, else its first.
	var plain utls.CurveID
	switch i := slices.IndexFunc(ks.KeyShares, func(k utls.KeyShare) bool { return groupPlain(k.Group) }); {
	case groupPlain(asked):
		plain = asked
	case sent(utls.X25519):
		plain = utls.X25519
	case i >= 0:
		plain = ks.KeyShares[i].Group
	}
	var out []utls.KeyShare
	keyed := false
	for _, k := range ks.KeyShares {
		if groupGrease(k.Group) {
			out = append(out, k)
		}
	}
	if sent(utls.X25519MLKEM768) || asked == utls.X25519MLKEM768 {
		out, keyed = append(out, utls.KeyShare{Group: utls.X25519MLKEM768}), true
	}
	if plain == 0 && !keyed {
		// Only keys the library cannot make: the first it can, of what the
		// client says it takes.
		i := slices.IndexFunc(offered, groupKeyed)
		if i < 0 {
			return false
		}
		plain = offered[i]
	}
	if plain != 0 {
		out = append(out, utls.KeyShare{Group: plain})
	}
	ks.KeyShares = out
	return true
}

// retryRandom is the random of a ServerHello that is a HelloRetryRequest
// (RFC 8446 § 4.1.3).
var retryRandom = []byte{
	0xCF, 0x21, 0xAD, 0x74, 0xE5, 0x9A, 0x61, 0x11, 0xBE, 0x1D, 0x8C, 0x02, 0x1E, 0x65, 0xB8, 0x91,
	0xC2, 0xA2, 0x11, 0x16, 0x7A, 0xBB, 0x8C, 0x5E, 0x07, 0x9E, 0x09, 0xE2, 0xC8, 0xA8, 0x33, 0x9C,
}

// askedGroup is the group the first TLS record from an origin asks for a key
// in, 0 when it asks for none.
func askedGroup(b []byte) utls.CurveID {
	const extKeyShare = 0x0033
	// Record header, handshake header, version, random, session id.
	p := 5 + 4 + 2
	if len(b) < p+33 || b[0] != recordHandshake || b[5] != 2 || !bytes.Equal(b[p:p+32], retryRandom) {
		return 0
	}
	p += 32
	p += 1 + int(b[p]) + 2 + 1 // the cipher suite and the compression
	if len(b) < p+2 {
		return 0
	}
	end := min(len(b), p+2+int(binary.BigEndian.Uint16(b[p:])))
	for p += 2; p+4 <= end; {
		t, n := binary.BigEndian.Uint16(b[p:]), int(binary.BigEndian.Uint16(b[p+2:]))
		p += 4
		if t == extKeyShare && n == 2 && p+2 <= end {
			return utls.CurveID(binary.BigEndian.Uint16(b[p:]))
		}
		p += n
	}
	return 0
}

// firstWords keeps the start of what the other end said.
type firstWords struct {
	net.Conn
	said []byte
	done bool
}

// firstWordsMax is past any HelloRetryRequest.
const firstWordsMax = 2 << 10

func (f *firstWords) Read(b []byte) (int, error) {
	n, err := f.Conn.Read(b)
	if !f.done && n > 0 {
		f.said = append(f.said, b[:min(n, firstWordsMax-len(f.said))]...)
		f.done = len(f.said) == firstWordsMax
	}
	return n, err
}

// NetConn is the connection itself, for what is done to the socket.
func (f *firstWords) NetConn() net.Conn { return f.Conn }

// tlsMemory is what one client's TLS connections leave for its next ones: its
// session tickets, and the group each origin asked for a key in.
type tlsMemory struct {
	utls.ClientSessionCache

	mu     sync.Mutex
	groups map[string]utls.CurveID
}

// groupsPerClient is how many origins' groups are remembered.
const groupsPerClient = 1024

func newTLSMemory() *tlsMemory {
	return &tlsMemory{ClientSessionCache: utls.NewLRUClientSessionCache(sessionsPerClient), groups: map[string]utls.CurveID{}}
}

func (m *tlsMemory) group(host string) utls.CurveID {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.groups[host]
}

func (m *tlsMemory) asked(host string, g utls.CurveID) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.groups) >= groupsPerClient {
		clear(m.groups)
	}
	m.groups[host] = g
}

// forget drops the ticket kept for host, if there is one. (Putting nil where
// there is none would add an empty entry.)
func (m *tlsMemory) forget(host string) {
	if m == nil {
		return
	}
	if _, ok := m.Get(host); ok {
		m.Put(host, nil)
	}
}
