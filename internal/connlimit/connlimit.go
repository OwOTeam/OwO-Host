// Package connlimit keeps clients that stop reading or sending, or open connections without end,
// from holding the panel's memory. It limits how long nothing may move, never how long a request
// takes: event streams, consoles, terminals, downloads and uploads go on as long as they need.
package connlimit

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	PerAddress = 64  // connections from one address; loopback, where a reverse proxy may be, has no share
	PerNetwork = 256 // from one IPv6 network (/64): a single machine may use any number of its addresses
	Total      = 512 // connections from everywhere
	Streams    = 100 // requests at the same time on one HTTP/2 connection
)

type keyConn struct{}

// Remember lets Keep find the connection of a request; it is for http.Server.ConnContext.
func Remember(ctx context.Context, c net.Conn) context.Context {
	if t, ok := c.(*tls.Conn); ok {
		c = t.NetConn()
	}
	if n, ok := c.(*conn); ok {
		return context.WithValue(ctx, keyConn{}, n)
	}
	return ctx
}

// Keep says whether the connection of this request belongs to someone who is signed in: then it is not
// given up for others when all places are taken. Each request says it anew, so an account that is gone
// does not go on holding places.
func Keep(ctx context.Context, signedIn bool) {
	if n, ok := ctx.Value(keyConn{}).(*conn); ok {
		n.kept.Store(signedIn)
	}
}

// Counter counts the open connections of all listeners together.
type Counter struct {
	perAddress, perNetwork, total int
	stall                         time.Duration

	mu     sync.Mutex
	from   map[netip.Addr][]*conn // oldest first
	open   int
	warned time.Time
}

// NewCounter ends connections whose client takes nothing of what is sent for stall.
func NewCounter(stall time.Duration) *Counter {
	return &Counter{perAddress: PerAddress, perNetwork: PerNetwork, total: Total, stall: stall, from: map[netip.Addr][]*conn{}}
}

// Listen returns ln with its connections counted and watched; those over a limit are closed at once.
func (c *Counter) Listen(ln net.Listener) net.Listener { return listener{ln, c} }

type listener struct {
	net.Listener
	counter *Counter
}

func (l listener) Accept() (net.Conn, error) {
	for {
		raw, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		c := &conn{Conn: raw, counter: l.counter}
		if a, err := netip.ParseAddrPort(raw.RemoteAddr().String()); err == nil {
			c.from = a.Addr().Unmap().WithZone("")
		}
		if l.counter.enter(c) {
			return c, nil
		}
		raw.Close()
	}
}

// enter gives n a place. When all are taken, one that nobody has signed in on is given up for it, from
// the address that holds the most of them. So a few machines cannot keep others out, nor throw out
// those who are at work, however many addresses they use.
func (c *Counter) enter(n *conn) bool {
	c.mu.Lock()
	mine := len(c.from[n.from])
	loose := 0 // those without a sign-in: having some at work is no reason to be refused another
	for _, o := range c.from[n.from] {
		if !o.kept.Load() {
			loose++
		}
	}
	room := n.from.IsLoopback() || mine < c.perAddress
	var out *conn
	switch network := networkOf(n.from); {
	case !room:
	case network.IsValid() && c.count(network) >= c.perNetwork:
		out = c.spare(loose, network.Contains)
		room = out != nil
	case c.open >= c.total:
		out = c.spare(loose, func(netip.Addr) bool { return true })
		room = out != nil
	}
	if out != nil {
		c.remove(out)
	}
	if room {
		c.open++
		c.from[n.from] = append(c.from[n.from], n)
	}
	if now := time.Now(); (!room || out != nil) && now.Sub(c.warned) > time.Minute { // once in a while, or the log fills instead
		c.warned = now
		slog.Warn("too many connections; closing some", "client", n.from, "fromClient", mine, "open", c.open)
	}
	c.mu.Unlock()
	if out != nil {
		out.Conn.Close()
	}
	return room
}

// networkOf is the /64 of an IPv6 address; the zero prefix, which is not valid, for any other.
func networkOf(a netip.Addr) netip.Prefix {
	if !a.Is6() || a.IsLoopback() {
		return netip.Prefix{}
	}
	return netip.PrefixFrom(a, 64).Masked()
}

func (c *Counter) count(network netip.Prefix) (n int) {
	for a, list := range c.from {
		if network.Contains(a) {
			n += len(list)
		}
	}
	return n
}

// spare is the newest connection without a sign-in of the address that holds the most of them, among
// those that match. An address with loose ones itself gets none from one that has hardly more; its first
// comes in as long as there is one to give up.
func (c *Counter) spare(loose int, match func(netip.Addr) bool) *conn {
	var most []*conn
	for a, list := range c.from {
		if a.IsLoopback() || !match(a) || len(list) <= len(most) {
			continue
		}
		if loose := slices.DeleteFunc(slices.Clone(list), func(n *conn) bool { return n.kept.Load() }); len(loose) > len(most) {
			most = loose
		}
	}
	if len(most) == 0 || loose > 0 && len(most) <= loose+1 {
		return nil
	}
	return most[len(most)-1]
}

// remove takes a connection out of the count, once. The caller holds the lock.
func (c *Counter) remove(n *conn) {
	i := slices.Index(c.from[n.from], n)
	if i < 0 {
		return
	}
	c.open--
	if c.from[n.from] = slices.Delete(c.from[n.from], i, i+1); len(c.from[n.from]) == 0 {
		delete(c.from, n.from)
	}
}

func (c *Counter) leave(n *conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.remove(n)
}

// conn fails a write of which nothing gets through for stall. Each write sets its own deadline, so
// a connection without anything to send may stay silent.
type conn struct {
	net.Conn
	counter *Counter
	from    netip.Addr
	kept    atomic.Bool // someone signed in on it, see Keep

	mu    sync.Mutex
	limit time.Time // the deadline the user of the connection set, if any
}

func (c *conn) Close() error {
	defer c.counter.leave(c)
	return c.Conn.Close()
}

// CloseWrite lets net/http end a plain connection so that the client still reads the answer.
func (c *conn) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return nil
}

func (c *conn) SetDeadline(t time.Time) error {
	return errors.Join(c.Conn.SetReadDeadline(t), c.SetWriteDeadline(t))
}

func (c *conn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.limit = t
	return c.arm()
}

// arm sets the nearer of the two deadlines. The caller holds mu.
func (c *conn) arm() error {
	return c.Conn.SetWriteDeadline(nearer(time.Now().Add(c.counter.stall), c.limit))
}

func (c *conn) Write(p []byte) (int, error) {
	done := 0
	for {
		c.mu.Lock()
		err := c.arm()
		c.mu.Unlock()
		if err != nil {
			return done, err
		}
		n, err := c.Conn.Write(p[done:])
		done += n
		if n == 0 || !errors.Is(err, os.ErrDeadlineExceeded) || c.expired() {
			return done, err
		}
	}
}

func (c *conn) expired() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.limit.IsZero() && !time.Now().Before(c.limit)
}

// nearer is the earlier of stall and limit; a zero limit is none.
func nearer(stall, limit time.Time) time.Time {
	if !limit.IsZero() && limit.Before(stall) {
		return limit
	}
	return stall
}
