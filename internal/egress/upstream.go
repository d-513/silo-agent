package egress

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	utls "github.com/refraction-networking/utls"
)

const (
	// sessionCaches bounds how many clients' TLS session caches are kept, and
	// sessionsPerClient how many origins each remembers.
	sessionCaches     = 4096
	sessionsPerClient = 256
	// originHandshake bounds one TLS handshake with an origin, and
	// originBudget the whole of reaching one, every try of it: less than the
	// 30 s a browser gives its own handshake with the gateway, which waits
	// for this one, so the box is always told what went wrong.
	originHandshake = 12 * time.Second
	originBudget    = 25 * time.Second
)

// originConn is one connection to an origin. A decrypted box connection keeps
// its own for as long as it lives (see Proxy.mitm), so the origin sees the
// connections the box makes, kept alive, multiplexed and closed when the box
// does, instead of a new one for every request.
type originConn struct {
	conn   net.Conn
	br     *wire
	host   string
	port   int
	secure bool
	// addr is the address it is connected to; a request sent over it is
	// judged by that. Not set where a test dials.
	addr netip.Addr
	// proto is what the origin chose: h2, http/1.1, or "" (HTTP/1.1).
	proto string
	// used is set once a request was answered over it, waited once it sat
	// with nothing to do: either way the origin may have closed it meanwhile,
	// and a request that finds it so is sent again on a new one.
	used, waited bool

	idle *vigil
}

func (u *originConn) Close() error { return u.conn.Close() }

// addrs is what a request over u is judged by.
func (u *originConn) addrs() []netip.Addr {
	if u == nil || !u.addr.IsValid() {
		return nil
	}
	return []netip.Addr{u.addr}
}

// watch reads the idle connection in the background, so an origin closing it
// is noticed while the box is not asking anything; gone, when set, is called
// then.
func (u *originConn) watch(gone func()) {
	u.waited = true
	u.idle = keepVigil(u.conn, u.br.Reader, func(error) {
		if gone != nil {
			gone()
		}
	})
}

// resume stops the watch before the next request and reports whether the
// connection is still good to send on.
func (u *originConn) resume() bool {
	if u.idle == nil {
		return true
	}
	open := u.idle.end()
	u.idle = nil
	return open
}

// vigil waits on a connection nothing is being read from, to hear at once
// that its other end left. What arrives meanwhile stays in the reader.
type vigil struct {
	conn   net.Conn
	ending atomic.Bool
	done   chan error
}

// errSpoke is an end that wrote while nothing was asked of it.
var errSpoke = errors.New("bytes arrived")

// keepVigil begins one. gone is called, from another goroutine, if the other
// end closes, or sends what nobody asked for, before end.
func keepVigil(conn net.Conn, br *bufio.Reader, gone func(error)) *vigil {
	v := &vigil{conn: conn, done: make(chan error, 1)}
	go func() {
		_, err := br.Peek(1)
		if err == nil {
			err = errSpoke
		}
		if !v.ending.Load() && !isDeadline(err) && gone != nil {
			gone(err)
		}
		v.done <- err
	}()
	return v
}

// end stops waiting and reports whether the connection is still open and
// quiet. The reader is the caller's again once it returns.
func (v *vigil) end() bool {
	return isDeadline(v.stop())
}

func (v *vigil) stop() error {
	v.ending.Store(true)
	_ = v.conn.SetReadDeadline(time.Unix(1, 0))
	err := <-v.done
	_ = v.conn.SetReadDeadline(time.Time{})
	return err
}

func isDeadline(err error) bool {
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// staleConn reports an error that says the origin had closed the connection
// before the request reached it.
func staleConn(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) || errors.Is(err, net.ErrClosed)
}

// dialOrigin opens a connection to host:port, over TLS when secure, mirroring
// hello (nil: none to mirror), its ALPN narrowed to only when set. On failure
// it names the stage that failed.
//
// Nothing has been sent by the time a handshake fails, so it is always safe
// to make again, and worth it: a connection dropped halfway is an ordinary
// event, a session ticket the origin no longer takes is another, and to the
// box either would be a site that is broken every now and then. No second try
// offers a ticket. A failure that was the gateway's own (the library could not
// carry the hello through) is met with the key the origin asked for, when that
// was it (see shares.go), else with Go's own hello.
func (p *Proxy) dialOrigin(ctx context.Context, g *Guard, c *Client, host string, port int, secure bool, hello []byte, only string) (*originConn, string, error) {
	ctx, cancel := context.WithTimeout(ctx, originBudget)
	defer cancel()
	memory := p.tlsMemory(c)
	again, keyed, plain := false, false, false
	for {
		raw, err := p.dial(ctx, g, c, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return nil, stageDial, err
		}
		u := &originConn{conn: raw, host: host, port: port, secure: secure}
		if p.Dial == nil {
			u.addr = addrOf(raw.RemoteAddr())
		}
		if secure {
			group := memory.group(host)
			hctx, done := context.WithTimeout(ctx, originHandshake)
			missing := p.missingIssuer(hctx, g, c)
			tc, proto, err := dialTLS(hctx, raw, host, originHello{hello: hello, only: only, memory: memory, plain: plain,
				verify: func(cs utls.ConnectionState) error { return verifyOrigin(cs, host, p.Roots, missing) }})
			done()
			if err != nil {
				raw.Close()
				memory.forget(host)
				if ctx.Err() != nil || badCertificate(err) {
					return nil, stageTLS, err
				}
				switch ours := !fromOrigin(err) && !staleConn(err) && !isTimeout(err); {
				case ours && !keyed && !plain && memory.group(host) != group:
					keyed = true
				case ours && !plain:
					log.Printf("egress: tls %s:%d: the mirrored hello failed here (%s); trying a plain one", host, port, plainErr(err))
					plain = true
				case !ours && !again:
					again = true
				default:
					// It was no accident.
					return nil, stageTLS, err
				}
				continue
			}
			u.conn, u.proto = tc, proto
		}
		u.br = newWire(u.conn, 16<<10)
		return u, "", nil
	}
}

// tlsMemory is what the client's own TLS connections left for its next ones.
// It is per client (a Bot's box, a sidecar), never shared: a ticket one Bot got
// and another used would tell the origin they are one.
func (p *Proxy) tlsMemory(c *Client) *tlsMemory {
	if c == nil {
		return nil
	}
	key := c.Kind + "/" + c.BotID + "/" + c.ConnectorID
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	if p.caches == nil || len(p.caches) >= sessionCaches {
		p.caches = map[string]*tlsMemory{}
	}
	m := p.caches[key]
	if m == nil {
		m = newTLSMemory()
		p.caches[key] = m
	}
	return m
}
