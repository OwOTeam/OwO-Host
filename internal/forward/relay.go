package forward

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const (
	dialTimeout  = 10 * time.Second
	probeTimeout = 3 * time.Second
	udpAnswer    = 500 * time.Millisecond // how long a UDP probe waits for a refusal
	copyBuffer   = 32 << 10
	maxDatagram  = 64 << 10
)

// limits keep one client, or connections that nobody uses any more, from taking a whole rule.
type limits struct {
	connections int           // per rule, at the same time
	perClient   int           // of these, from one client address
	linger      time.Duration // how long a direction may be silent once the other has ended
	idle        time.Duration // how long a UDP client may be silent
	answered    time.Duration // the same for one that asked once and has its answer
}

var usualLimits = limits{connections: 512, perClient: 256, linger: 2 * time.Minute, idle: 2 * time.Minute, answered: 15 * time.Second}

// totals count since the rule was added. Up goes to the target, down comes back.
type totals struct {
	up, down, connections, failed, refused, lastActive atomic.Int64
}

// conn is one client: a TCP connection, or the UDP packets from one address.
type conn struct {
	client   netip.AddrPort
	since    time.Time
	up, down atomic.Int64
}

// relay runs one enabled rule until its context ends.
type relay struct {
	limits
	allow   func(netip.Addr) string // Options.Target
	rule    Rule
	totals  *totals
	now     func() time.Time
	retry   time.Duration // between attempts to listen
	recheck time.Duration // between probes of a target that does not answer
	done    chan struct{}

	mu         sync.Mutex
	listenCode string
	listening  time.Time // zero while not listening
	targetCode string
	targetAt   time.Time // zero before the first check
	conns      map[*conn]struct{}
}

// listener is an open port: serve returns once it is closed.
type listener interface {
	serve(ctx context.Context, r *relay)
	Close() error
}

// open takes the rule's port, or returns the code of what is in the way.
func open(rule Rule) (listener, string) {
	if rule.Protocol == "udp" {
		pc, err := net.ListenPacket(rule.network(), rule.listen())
		if err != nil {
			return nil, listenCode(err)
		}
		return udpListener{pc.(*net.UDPConn)}, ""
	}
	ln, err := net.Listen(rule.network(), rule.listen())
	if err != nil {
		return nil, listenCode(err)
	}
	return tcpListener{ln}, ""
}

func listenCode(err error) string {
	switch {
	case errors.Is(err, errInUse):
		return CodePortInUse
	case errors.Is(err, errAccess):
		return CodePrivilege
	case errors.Is(err, errNoAddress):
		return CodeNoAddress
	}
	return CodeListenFailed
}

func targetCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errRefused):
		return CodeClosed
	}
	return CodeUnreachable
}

var errTarget = errors.New("not a target any more")

// refused says why the rule's target must not be used now. It was allowed when the rule was added,
// but this host's own addresses change, and so may the file of rules.
func refused(allow func(netip.Addr) string, rule Rule) string {
	ip, err := netip.ParseAddr(rule.TargetIP)
	if err != nil {
		return CodeTargetAddress
	}
	return allow(ip)
}

// probe tries the target once.
func probe(ctx context.Context, rule Rule) string {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	var d net.Dialer
	c, err := d.DialContext(ctx, rule.Protocol, rule.target())
	if err != nil {
		return targetCode(err)
	}
	defer c.Close()
	if rule.Protocol == "tcp" {
		return ""
	}
	// Only a refusal tells something about a UDP port; most services ignore an empty packet.
	c.SetDeadline(time.Now().Add(udpAnswer))
	if _, _, err := c.(*net.UDPConn).WriteMsgUDP(nil, nil, nil); err != nil {
		return targetCode(err)
	}
	switch _, err := c.Read(make([]byte, 1)); {
	case err == nil:
		return ""
	case errors.Is(err, errRefused):
		return CodeClosed
	}
	return CodeUnknown
}

// run listens, and tries again while the port cannot be had. first is the already open port, or nil;
// the caller has set the listening state for it.
func (r *relay) run(ctx context.Context, first listener) {
	defer close(r.done)
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { r.watchTarget(ctx) })
	for l := first; ; {
		if l != nil {
			stop := context.AfterFunc(ctx, func() { l.Close() })
			l.serve(ctx, r)
			stop()
			l.Close()
		}
		if !wait(ctx, r.retry) {
			return
		}
		var code string
		l, code = open(r.rule)
		r.setListening(code)
	}
}

// watchTarget checks the target once, then only while it does not answer: regular checks of a
// working service would fill its log. Real connections report how they went themselves.
func (r *relay) watchTarget(ctx context.Context) {
	r.probeTarget(ctx)
	for wait(ctx, r.recheck) {
		r.mu.Lock()
		code := r.targetCode
		r.mu.Unlock()
		if code != "" && code != CodeUnknown {
			r.probeTarget(ctx)
		}
	}
}

// probeTarget keeps what the probe found, unless a real connection told more while it ran.
func (r *relay) probeTarget(ctx context.Context) string {
	started := r.now()
	code := refused(r.allow, r.rule)
	if code == "" {
		code = probe(ctx, r.rule)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.targetAt.Before(started) {
		r.targetCode, r.targetAt = code, r.now()
	}
	return code
}

// wait reports false when ctx ended first.
func wait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (r *relay) setListening(code string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.listenCode, r.listening = code, time.Time{}
	if code == "" {
		r.listening = r.now()
	}
}

func (r *relay) setTarget(code string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.targetCode, r.targetAt = code, r.now()
}

// enter registers a client, or returns nil when there are too many, in all or from its address.
func (r *relay) enter(client netip.AddrPort) *conn {
	client = netip.AddrPortFrom(client.Addr().Unmap(), client.Port())
	r.mu.Lock()
	defer r.mu.Unlock()
	same := 0
	for c := range r.conns {
		if c.client.Addr() == client.Addr() {
			same++
		}
	}
	if len(r.conns) >= r.connections || same >= r.perClient {
		r.totals.refused.Add(1)
		return nil
	}
	c := &conn{client: client, since: r.now()}
	r.conns[c] = struct{}{}
	r.totals.connections.Add(1)
	r.totals.lastActive.Store(r.now().Unix())
	return c
}

func (r *relay) leave(c *conn) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.conns, c)
}

func (r *relay) countUp(c *conn, n int) {
	c.up.Add(int64(n))
	r.totals.up.Add(int64(n))
	r.totals.lastActive.Store(r.now().Unix())
}

func (r *relay) countDown(c *conn, n int) {
	c.down.Add(int64(n))
	r.totals.down.Add(int64(n))
	r.totals.lastActive.Store(r.now().Unix())
}

// dial connects a client to the target and remembers whether that worked.
func (r *relay) dial(ctx context.Context) (net.Conn, error) {
	if code := refused(r.allow, r.rule); code != "" {
		r.totals.failed.Add(1)
		r.setTarget(code)
		return nil, errTarget
	}
	d := net.Dialer{Timeout: dialTimeout}
	c, err := d.DialContext(ctx, r.rule.Protocol, r.rule.target())
	if ctx.Err() != nil {
		return c, err
	}
	if err != nil {
		r.totals.failed.Add(1)
	}
	if err != nil || r.rule.Protocol == "tcp" {
		r.setTarget(targetCode(err))
	}
	return c, err
}

type tcpListener struct{ net.Listener }

func (l tcpListener) serve(ctx context.Context, r *relay) {
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		client, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			wait(ctx, 100*time.Millisecond) // out of file handles, for example
			continue
		}
		c := r.enter(client.RemoteAddr().(*net.TCPAddr).AddrPort())
		if c == nil {
			client.Close()
			continue
		}
		wg.Go(func() {
			defer r.leave(c)
			defer client.Close()
			target, err := r.dial(ctx)
			if err != nil {
				return
			}
			defer target.Close()
			// Ending the rule ends its connections.
			stop := context.AfterFunc(ctx, func() { client.Close(); target.Close() })
			defer stop()
			var back sync.WaitGroup
			var half atomic.Bool
			back.Go(func() { r.pipe(client, target, &half, func(n int) { r.countDown(c, n) }) })
			r.pipe(target, client, &half, func(n int) { r.countUp(c, n) })
			back.Wait()
		})
	}
}

// pipe copies until src ends, then tells dst that nothing more comes. The other direction goes on
// for as long as data moves: half is set once either has ended, and from then on a direction that is
// silent for linger ends too. A connection that broke, rather than ended, takes both down.
func (r *relay) pipe(dst, src net.Conn, half *atomic.Bool, count func(int)) {
	buf := make([]byte, copyBuffer)
	for {
		if half.Load() {
			src.SetReadDeadline(time.Now().Add(r.linger))
		}
		n, err := src.Read(buf)
		if n > 0 {
			if e := r.pass(dst, buf[:n], half); e != nil {
				src.Close()
				dst.Close()
				return
			}
			count(n)
		}
		if err == nil {
			continue
		}
		if tcp, ok := dst.(*net.TCPConn); ok && errors.Is(err, io.EOF) {
			tcp.CloseWrite()
			half.Store(true)
			// The other direction may be waiting already, to read from dst or to write to src.
			until := time.Now().Add(r.linger)
			dst.SetReadDeadline(until)
			src.SetWriteDeadline(until)
			return
		}
		src.Close()
		dst.Close()
		return
	}
}

// pass writes data. Once half is set, a receiver that takes nothing for linger is an error.
func (r *relay) pass(dst net.Conn, data []byte, half *atomic.Bool) error {
	for {
		if half.Load() {
			dst.SetWriteDeadline(time.Now().Add(r.linger))
		}
		n, err := dst.Write(data)
		if n == 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
			return err
		}
		data = data[n:]
	}
}

type udpListener struct{ *net.UDPConn }

type udpSession struct {
	*conn
	target   net.Conn
	active   atomic.Int64 // UnixNano of the last packet either way
	sent     atomic.Int64 // packets from the client
	answered atomic.Bool
}

// ends is when s gives its place back if nothing more comes. Many programs, such as those asking a
// DNS server, use a new port for every question, so one question with its answer ends early.
func (r *relay) ends(s *udpSession) time.Time {
	last := time.Unix(0, s.active.Load())
	if s.sent.Load() == 1 && s.answered.Load() {
		return last.Add(r.answered)
	}
	return last.Add(r.idle)
}

// longestIdle is the session to end so that a client at address gets a place: one of its own when it
// has its share, any when the rule is full, and nil while there is room.
func (r *relay) longestIdle(sessions map[netip.AddrPort]*udpSession, address netip.Addr) *udpSession {
	var oldest, own *udpSession
	same := 0
	older := func(s, than *udpSession) bool { return than == nil || s.active.Load() < than.active.Load() }
	for _, s := range sessions {
		if older(s, oldest) {
			oldest = s
		}
		if s.client.Addr() != address {
			continue
		}
		same++
		if older(s, own) {
			own = s
		}
	}
	switch {
	case same >= r.perClient:
		return own
	case len(sessions) >= r.connections:
		return oldest
	}
	return nil
}

// serve gives every client address its own socket to the target, so answers find their way back. A
// new client always gets a place: when there is none, the one that was silent longest gives up its own.
func (l udpListener) serve(ctx context.Context, r *relay) {
	var wg sync.WaitGroup
	defer wg.Wait()
	var mu sync.Mutex
	sessions := map[netip.AddrPort]*udpSession{}
	end := func(s *udpSession) {
		mu.Lock()
		defer mu.Unlock()
		r.leave(s.conn)
		if sessions[s.client] == s {
			delete(sessions, s.client)
		}
		s.target.Close()
	}
	buf := make([]byte, maxDatagram)
	for {
		n, from, err := l.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			wait(ctx, 10*time.Millisecond) // Windows reports a client that went away here
			continue
		}
		from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
		mu.Lock()
		s := sessions[from]
		mu.Unlock()
		if s == nil {
			mu.Lock()
			old := r.longestIdle(sessions, from.Addr())
			mu.Unlock()
			if old != nil {
				end(old)
			}
			c := r.enter(from)
			if c == nil {
				continue
			}
			target, err := r.dial(ctx)
			if err != nil {
				r.leave(c)
				continue
			}
			s = &udpSession{conn: c, target: target}
			s.active.Store(r.now().UnixNano())
			mu.Lock()
			sessions[from] = s
			mu.Unlock()
			stop := context.AfterFunc(ctx, func() { target.Close() })
			wg.Go(func() {
				defer stop()
				l.answers(r, s, from)
				end(s)
			})
		}
		s.active.Store(r.now().UnixNano())
		s.sent.Add(1)
		if _, err := s.target.Write(buf[:n]); err == nil {
			r.countUp(s.conn, n)
		}
	}
}

// answers returns the target's packets to the client until both are silent and r.ends has come.
func (l udpListener) answers(r *relay, s *udpSession, to netip.AddrPort) {
	buf := make([]byte, maxDatagram)
	for {
		s.target.SetReadDeadline(r.ends(s))
		n, err := s.target.Read(buf)
		var timeout net.Error
		switch {
		case err == nil:
			s.active.Store(r.now().UnixNano())
			s.answered.Store(true)
			r.setTarget("")
			if _, err := l.WriteToUDPAddrPort(buf[:n], to); err == nil {
				r.countDown(s.conn, n)
			}
		case errors.Is(err, errRefused):
			r.totals.failed.Add(1)
			r.setTarget(CodeClosed)
			return
		case errors.As(err, &timeout) && timeout.Timeout() && r.now().Before(r.ends(s)):
			// The client sent something meanwhile.
		default:
			return
		}
	}
}
