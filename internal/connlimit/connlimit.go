// Package connlimit keeps clients that stop reading or sending, or open connections without end,
// from holding the panel's memory. It limits how long nothing may move, never how long a request
// takes: event streams, consoles, terminals, downloads and uploads go on as long as they need.
package connlimit

import (
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"sync"
	"time"
)

const (
	PerAddress = 64  // connections from one address; loopback, where a reverse proxy may be, has no share
	Total      = 512 // connections from everywhere
	Streams    = 100 // requests at the same time on one HTTP/2 connection
)

// Counter counts the open connections of all listeners together.
type Counter struct {
	perAddress, total int
	stall             time.Duration

	mu     sync.Mutex
	from   map[netip.Addr]int
	open   int
	warned time.Time
}

// NewCounter ends connections whose client takes nothing of what is sent for stall.
func NewCounter(stall time.Duration) *Counter {
	return &Counter{perAddress: PerAddress, total: Total, stall: stall, from: map[netip.Addr]int{}}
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
		var from netip.Addr
		if a, err := netip.ParseAddrPort(raw.RemoteAddr().String()); err == nil {
			from = a.Addr().Unmap()
		}
		if l.counter.enter(from) {
			return &conn{Conn: raw, stall: l.counter.stall, leave: sync.OnceFunc(func() { l.counter.leave(from) })}, nil
		}
		raw.Close()
	}
}

func (c *Counter) enter(from netip.Addr) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.open < c.total && (from.IsLoopback() || c.from[from] < c.perAddress) {
		c.open++
		c.from[from]++
		return true
	}
	if now := time.Now(); now.Sub(c.warned) > time.Minute { // once in a while, or the log fills instead
		c.warned = now
		slog.Warn("too many connections; closing new ones", "client", from, "fromClient", c.from[from], "open", c.open)
	}
	return false
}

func (c *Counter) leave(from netip.Addr) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.open--
	if c.from[from]--; c.from[from] == 0 {
		delete(c.from, from)
	}
}

// conn fails a write of which nothing gets through for stall. Each write sets its own deadline, so
// a connection without anything to send may stay silent.
type conn struct {
	net.Conn
	stall time.Duration
	leave func()

	mu    sync.Mutex
	limit time.Time // the deadline the user of the connection set, if any
}

func (c *conn) Close() error {
	defer c.leave()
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
	return c.Conn.SetWriteDeadline(nearer(time.Now().Add(c.stall), c.limit))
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
