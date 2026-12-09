package egress

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	utls "github.com/refraction-networking/utls"
)

// sessionCaches bounds how many clients' TLS session caches are kept, and
// sessionsPerClient how many origins each remembers.
const (
	sessionCaches     = 4096
	sessionsPerClient = 256
)

// originConn is one connection to an origin. A decrypted box connection keeps
// its own for as long as it lives (see Proxy.mitm), so the origin sees the
// connections the box makes, kept alive, multiplexed and closed when the box
// does, instead of a new one for every request.
type originConn struct {
	conn   net.Conn
	br     *bufio.Reader
	host   string
	port   int
	secure bool
	// proto is what the origin chose: h2, http/1.1, or "" (HTTP/1.1).
	proto string
	// used is set once a request went over it: a request that then finds it
	// closed under it may be sent again on a new one.
	used bool

	watching chan error
	resuming atomic.Bool
}

func (u *originConn) Close() error { return u.conn.Close() }

// errUnasked is an origin that wrote while nothing was asked of it.
var errUnasked = errors.New("the origin wrote between requests")

// watch reads the idle connection in the background, so an origin closing it
// is noticed while the box is not asking anything. gone, when set, is called
// then (not when resume stops the watch).
func (u *originConn) watch(gone func()) {
	ch := make(chan error, 1)
	u.watching = ch
	go func() {
		_, err := u.br.Peek(1)
		if err == nil {
			err = errUnasked
		}
		if !u.resuming.Load() && !isDeadline(err) && gone != nil {
			gone()
		}
		ch <- err
	}()
}

// resume stops the watch before the next request and reports whether the
// connection is still good to send on.
func (u *originConn) resume() bool {
	if u.watching == nil {
		return true
	}
	u.resuming.Store(true)
	_ = u.conn.SetReadDeadline(time.Unix(1, 0))
	err := <-u.watching
	u.watching = nil
	u.resuming.Store(false)
	_ = u.conn.SetReadDeadline(time.Time{})
	return isDeadline(err)
}

func isDeadline(err error) bool {
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// staleConn reports an error that says a kept-alive connection had been closed
// by the origin before the request reached it: the request may be sent again.
func staleConn(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}

// dialOrigin opens a connection to host:port, over TLS when secure, mirroring
// hello (nil: none to mirror), its ALPN narrowed to only when set. On failure
// it names the stage that failed.
func (p *Proxy) dialOrigin(ctx context.Context, g *Guard, c *Client, host string, port int, secure bool, hello []byte, only string) (*originConn, string, error) {
	raw, err := p.dial(ctx, g, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, stageDial, err
	}
	u := &originConn{conn: raw, host: host, port: port, secure: secure}
	if secure {
		_ = raw.SetDeadline(time.Now().Add(helloTimeout))
		tc, proto, err := dialTLS(raw, host, originHello{hello: hello, only: only, cache: p.sessionCache(c), roots: p.Roots})
		if err != nil {
			raw.Close()
			return nil, stageTLS, err
		}
		_ = raw.SetDeadline(time.Time{})
		u.conn, u.proto = tc, proto
	}
	u.br = bufio.NewReader(u.conn)
	return u, "", nil
}

// sessionCache is the client's own TLS session cache. It is per client (a
// Bot's box, a sidecar), never shared: a ticket one Bot got and another used
// would tell the origin they are one.
func (p *Proxy) sessionCache(c *Client) utls.ClientSessionCache {
	if c == nil {
		return nil
	}
	key := c.Kind + "/" + c.BotID + "/" + c.ConnectorID
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	if p.caches == nil || len(p.caches) >= sessionCaches {
		p.caches = map[string]utls.ClientSessionCache{}
	}
	sc := p.caches[key]
	if sc == nil {
		sc = utls.NewLRUClientSessionCache(sessionsPerClient)
		p.caches[key] = sc
	}
	return sc
}
