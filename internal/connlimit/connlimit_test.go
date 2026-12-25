package connlimit

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const stall = 300 * time.Millisecond

// panel is a server with short stalls and what its handlers reported when they ended.
type panel struct {
	*httptest.Server
	counter *Counter
	ended   chan error
}

func (p *panel) end(t *testing.T) error {
	t.Helper()
	select {
	case err := <-p.ended:
		return err
	case <-time.After(20 * stall):
		t.Fatal("the request goes on")
		return nil
	}
}

const large = 24 << 20 // more than the sockets on the way can hold

func newPanel(t *testing.T, secure bool) *panel {
	t.Helper()
	p := &panel{counter: NewCounter(stall), ended: make(chan error, 10)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /large", func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write(make([]byte, large))
		p.ended <- err
	})
	mux.HandleFunc("GET /small", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "small") })
	// The answer ends in what net/http sends after the handler has returned.
	mux.HandleFunc("GET /window", func(w http.ResponseWriter, r *http.Request) {
		w.Write(make([]byte, window))
		w.Write([]byte("end"))
	})
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		for range 3 {
			if r.URL.RawQuery == "own" { // a handler may also set deadlines itself
				rc.SetWriteDeadline(time.Now().Add(stall))
			}
			io.WriteString(w, "data\n")
			if err := rc.Flush(); err != nil {
				p.ended <- err
				return
			}
			if r.URL.RawQuery == "own" {
				rc.SetWriteDeadline(time.Time{})
			}
			time.Sleep(3 * stall)
		}
		p.ended <- r.Context().Err()
	})
	mux.HandleFunc("PUT /body", func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		if err == nil {
			time.Sleep(3 * stall) // work after the body has come, which no deadline may end
			err = r.Context().Err()
		}
		p.ended <- err
		if n != r.ContentLength {
			w.WriteHeader(http.StatusRequestTimeout)
		}
	})
	mux.HandleFunc("PUT /limited", func(w http.ResponseWriter, r *http.Request) {
		http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * stall))
		_, err := io.Copy(io.Discard, r.Body)
		p.ended <- err
	})
	// Only waiting for the client counts, not what the handler does between two reads.
	mux.HandleFunc("PUT /pausing", func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadFull(r.Body, make([]byte, 4))
		if err == nil {
			time.Sleep(3 * stall)
			_, err = io.Copy(io.Discard, r.Body)
		}
		p.ended <- err
	})
	mux.HandleFunc("PUT /unread", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "refused") })
	p.Server = httptest.NewUnstartedServer(Stalls{Write: stall, Read: stall}.Handler(mux))
	p.Listener = p.counter.Listen(p.Listener)
	p.EnableHTTP2 = secure
	if secure {
		p.StartTLS()
	} else {
		p.Start()
	}
	t.Cleanup(p.Close)
	return p
}

const window = 64 << 10

// client speaks HTTP/2 or HTTP/1.1; over HTTP/2 it takes window bytes of an answer before it is read.
func (p *panel) client(t *testing.T, http2 bool) *http.Client {
	t.Helper()
	protocols := new(http.Protocols)
	protocols.SetHTTP1(!http2)
	protocols.SetHTTP2(http2)
	transport := &http.Transport{
		Protocols: protocols, HTTP2: &http.HTTP2Config{MaxReceiveBufferPerStream: window},
		TLSClientConfig: p.Client().Transport.(*http.Transport).TLSClientConfig.Clone(),
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

// each runs test over HTTP/1.1, plain and encrypted, and over HTTP/2.
func each(t *testing.T, test func(t *testing.T, p *panel, c *http.Client, major int)) {
	t.Parallel()
	for name, x := range map[string]struct {
		secure bool
		major  int
	}{"http": {false, 1}, "https": {true, 1}, "http2": {true, 2}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPanel(t, x.secure)
			test(t, p, p.client(t, x.major == 2), x.major)
		})
	}
}

func get(t *testing.T, c *http.Client, url string, major int) *http.Response {
	t.Helper()
	res, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	if res.ProtoMajor != major {
		t.Fatal("spoke", res.Proto)
	}
	return res
}

func TestAClientThatStopsReadingIsLetGo(t *testing.T) {
	each(t, func(t *testing.T, p *panel, c *http.Client, major int) {
		res := get(t, c, p.URL+"/large", major)
		if err := p.end(t); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatal(err)
		}
		if n, err := io.Copy(io.Discard, res.Body); err == nil {
			t.Fatal("the answer looks complete with", n)
		}
		// Only the stalled request ends; others on the same HTTP/2 connection go on.
		if major == 2 {
			if body, err := io.ReadAll(get(t, c, p.URL+"/small", 2).Body); err != nil || string(body) != "small" {
				t.Fatalf("%q %v", body, err)
			}
			p.counter.mu.Lock()
			defer p.counter.mu.Unlock()
			if p.counter.open != 1 {
				t.Fatal("the connection was replaced")
			}
		}
	})
}

func TestTheLastPieceOfAnAnswerStallsToo(t *testing.T) {
	t.Parallel()
	p := newPanel(t, true)
	res := get(t, p.client(t, true), p.URL+"/window", 2)
	time.Sleep(3 * stall)
	if n, err := io.Copy(io.Discard, res.Body); err == nil {
		t.Fatal("the stream was still open and brought", n)
	}
}

func TestASlowDownloadGoesOn(t *testing.T) {
	each(t, func(t *testing.T, p *panel, c *http.Client, major int) {
		res := get(t, c, p.URL+"/large", major)
		start, part, sum := time.Now(), make([]byte, large/24), 0
		for range 24 {
			time.Sleep(stall / 3)
			n, err := io.ReadFull(res.Body, part)
			sum += n
			if err != nil {
				t.Fatalf("cut after %d bytes: %v", sum, err)
			}
		}
		if err := p.end(t); err != nil || time.Since(start) < 5*stall {
			t.Fatal(err, time.Since(start))
		}
	})
}

func TestAQuietStreamStaysOpen(t *testing.T) {
	each(t, func(t *testing.T, p *panel, c *http.Client, major int) {
		for _, res := range []*http.Response{get(t, c, p.URL+"/events", major), get(t, c, p.URL+"/events?own", major)} {
			body, err := io.ReadAll(res.Body)
			if err != nil || string(body) != "data\ndata\ndata\n" {
				t.Fatalf("%q %v", body, err)
			}
			if err := p.end(t); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// drip sends parts of a body with a pause before each, then waits for hold.
func drip(parts int, pause time.Duration, hold <-chan struct{}) io.Reader {
	r, w := io.Pipe()
	go func() {
		for range parts {
			time.Sleep(pause)
			w.Write([]byte("part"))
		}
		<-hold
		w.Close()
	}()
	return r
}

func put(t *testing.T, c *http.Client, url string, body io.Reader, size int) (*http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*stall)
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "PUT", url, body)
	req.ContentLength = int64(size)
	return c.Do(req)
}

func TestASlowUploadGoesOnAndAStalledOneEnds(t *testing.T) {
	each(t, func(t *testing.T, p *panel, c *http.Client, _ int) {
		now := make(chan struct{})
		close(now)
		res, err := put(t, c, p.URL+"/body", drip(12, stall/3, now), 12*4)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.end(t); err != nil || res.StatusCode != 200 {
			t.Fatal(res.Status, err)
		}
		res.Body.Close()
		if res, err := put(t, c, p.URL+"/body", drip(2, stall/3, t.Context().Done()), 1000); err != nil || res.StatusCode != http.StatusRequestTimeout {
			t.Fatal("the client is not told:", res, err)
		}
		if err := p.end(t); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatal(err)
		}
	})
}

func TestAHandlerMayPauseBetweenReads(t *testing.T) {
	each(t, func(t *testing.T, p *panel, c *http.Client, _ int) {
		now := make(chan struct{})
		close(now)
		put(t, c, p.URL+"/pausing", drip(6, stall/3, now), 6*4)
		if err := p.end(t); err != nil {
			t.Fatal(err)
		}
	})
}

// A handler's own limit for the whole body holds however steadily the client sends.
func TestAHandlersOwnLimitHolds(t *testing.T) {
	each(t, func(t *testing.T, p *panel, c *http.Client, _ int) {
		start := time.Now()
		put(t, c, p.URL+"/limited", drip(100, stall/3, t.Context().Done()), 1000)
		if err := p.end(t); !errors.Is(err, os.ErrDeadlineExceeded) || time.Since(start) > 8*stall {
			t.Fatal(err, time.Since(start))
		}
	})
}

// net/http reads what a handler left of the body, which may never come.
func TestABodyNobodyReadsDoesNotHoldTheAnswer(t *testing.T) {
	t.Parallel()
	p := newPanel(t, false)
	conn, err := net.Dial("tcp", p.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	io.WriteString(conn, "PUT /unread HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\nhal")
	conn.SetReadDeadline(time.Now().Add(10 * stall))
	if answer, err := io.ReadAll(conn); err != nil || !strings.HasSuffix(string(answer), "refused") {
		t.Fatalf("%q %v", answer, err)
	}
}

func TestConnectionsAreLimited(t *testing.T) {
	t.Parallel()
	counter := NewCounter(stall)
	counter.perAddress, counter.total = 2, 5
	inner := &fakeListener{conns: make(chan net.Conn)}
	ln := counter.Listen(inner)
	accepted := make(chan net.Conn, 20)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				close(accepted)
				return
			}
			accepted <- c
		}
	}()
	open := func(from string) net.Conn {
		t.Helper()
		c := &fakeConn{from: from, closed: make(chan struct{})}
		inner.conns <- c
		select {
		case got := <-accepted:
			return got
		case <-c.closed:
			return nil
		case <-time.After(5 * time.Second):
			t.Fatal("neither accepted nor closed")
			return nil
		}
	}
	first := open("192.168.1.5:1000")
	if first == nil || open("192.168.1.5:1001") == nil || open("192.168.1.5:1002") != nil || open("[::ffff:192.168.1.5]:1003") != nil {
		t.Fatal("two connections for one address")
	}
	first.Close()
	first.Close() // closing twice gives one place back
	if open("192.168.1.5:1004") == nil || open("192.168.1.5:1005") != nil {
		t.Fatal("a closed connection gives its place back")
	}
	for range 3 {
		if open("127.0.0.1:1") == nil {
			t.Fatal("loopback has no share of its own")
		}
	}
	if open("127.0.0.1:1") != nil {
		t.Fatal("the limit for all")
	}
	// Somebody new still gets in: the address with the most gives up its newest.
	before := slices.Clone(counter.from[netip.MustParseAddr("192.168.1.5")])
	if open("192.168.1.6:1") == nil || len(before) != 2 || !isClosed(before[1]) || isClosed(before[0]) || counter.open != 5 {
		t.Fatal("a newcomer is kept out by the others")
	}
	if open("192.168.1.6:2") != nil {
		t.Fatal("those who hold as much as the others get no more")
	}
	// An IPv6 network has a share of its own, however many addresses one machine uses.
	counter.perNetwork, counter.total = 3, 100
	for n := range 3 {
		if open(fmt.Sprintf("[fd00::%d]:1", n+1)) == nil {
			t.Fatal(n)
		}
	}
	held := counter.open
	if open("[fd00::9]:1") == nil || counter.open != held || counter.count(netip.MustParsePrefix("fd00::/64")) != 3 {
		t.Fatal("one more address of the network takes the place of another")
	}
	if open("[fd00:0:0:1::1]:1") == nil || open("192.168.1.7:1") == nil || counter.open != held+2 {
		t.Fatal("other networks have their own")
	}
	close(inner.conns)
	if _, more := <-accepted; more {
		t.Fatal("the listener's end is passed on")
	}
}

func isClosed(c *conn) bool {
	select {
	case <-c.Conn.(*fakeConn).closed:
		return true
	default:
		return false
	}
}

type fakeListener struct{ conns chan net.Conn }

func (l *fakeListener) Accept() (net.Conn, error) {
	if c, ok := <-l.conns; ok {
		return c, nil
	}
	return nil, net.ErrClosed
}
func (*fakeListener) Close() error   { return nil }
func (*fakeListener) Addr() net.Addr { return nil }

type fakeConn struct {
	net.Conn
	from   string
	closed chan struct{}
}

func (c *fakeConn) RemoteAddr() net.Addr { return fakeAddr(c.from) }
func (c *fakeConn) Close() error {
	select {
	case <-c.closed:
	default:
		close(c.closed)
	}
	return nil
}

type fakeAddr string

func (fakeAddr) Network() string  { return "tcp" }
func (a fakeAddr) String() string { return string(a) }

// A hijacked connection, such as a console's or a terminal's, may be silent in both directions.
func TestAHijackedConnectionStaysOpen(t *testing.T) {
	t.Parallel()
	server := httptest.NewUnstartedServer(Stalls{Write: stall, Read: stall}.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		rw.WriteString("HTTP/1.1 101 Switching Protocols\r\n\r\n")
		rw.Flush()
		io.Copy(conn, rw)
	})))
	counter := NewCounter(stall)
	server.Listener = counter.Listen(server.Listener)
	server.StartTLS()
	defer server.Close()
	conn, err := tls.Dial("tcp", server.Listener.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(40 * stall))
	io.WriteString(conn, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	in := bufio.NewReader(conn)
	in.ReadString('\n')
	in.ReadString('\n')
	for range 3 {
		time.Sleep(3 * stall)
		io.WriteString(conn, "ping\n")
		if line, err := in.ReadBytes('\n'); err != nil || !bytes.Equal(line, []byte("ping\n")) {
			t.Fatalf("%q %v", line, err)
		}
	}
}

// Whoever signed in keeps their connection, however many others come from however many addresses.
func TestSignedInConnectionsAreNotGivenUp(t *testing.T) {
	t.Parallel()
	c := NewCounter(stall)
	c.total, c.perNetwork = 20, 10
	enter := func(from string) (*conn, bool) {
		n := &conn{Conn: &fakeConn{from: from, closed: make(chan struct{})}, counter: c, from: netip.MustParseAddr(from)}
		return n, c.enter(n)
	}
	var kept []*conn
	for _, from := range []string{"192.168.1.5", "192.168.1.5", "192.168.1.5", "fd00::5", "fd00::5"} {
		n, _ := enter(from)
		n.kept.Store(true)
		kept = append(kept, n)
	}
	for n := range 500 {
		enter(fmt.Sprintf("192.168.%d.%d", 2+n/200, 1+n%200))
		enter(fmt.Sprintf("fd00::a:%x", n))
	}
	for _, n := range kept {
		if isClosed(n) {
			t.Fatal("someone at work was thrown out")
		}
	}
	if _, ok := enter("192.168.1.9"); !ok || c.open > 20 {
		t.Fatal("a newcomer still gets in", c.open)
	}
	// Having connections at work is no reason to be refused another one.
	if _, ok := enter("192.168.1.5"); !ok || c.open > 20 {
		t.Fatal("someone at work gets no second page", c.open)
	}
	// With nothing to give up, a newcomer has to wait.
	for _, list := range c.from {
		for _, n := range list {
			n.kept.Store(true)
		}
	}
	if _, ok := enter("192.168.1.10"); ok {
		t.Fatal("someone at work gave way")
	}
}

func TestARequestFindsItsConnection(t *testing.T) {
	t.Parallel()
	for name, start := range map[string]func(*httptest.Server){
		"plain":  (*httptest.Server).Start,
		"TLS":    (*httptest.Server).StartTLS,
		"HTTP/2": func(s *httptest.Server) { s.EnableHTTP2 = true; s.StartTLS() },
	} {
		counter := NewCounter(stall)
		s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			Keep(r.Context(), r.URL.Path == "/in")
		}))
		s.Config.ConnContext = Remember
		s.Listener = counter.Listen(s.Listener)
		start(s)
		// One connection, three requests: signed out, signed in, and signed out again.
		for _, path := range []string{"/", "/in", "/"} {
			res, err := s.Client().Get(s.URL + path)
			if err != nil {
				t.Fatal(name, err)
			}
			res.Body.Close()
			counter.mu.Lock()
			if counter.open != 1 {
				t.Error(name, "not the same connection:", counter.open)
			}
			for _, list := range counter.from {
				if got := list[0].kept.Load(); got != (path == "/in") {
					t.Error(name, path, got)
				}
			}
			counter.mu.Unlock()
		}
		s.Close()
	}
	Keep(t.Context(), true) // a request from elsewhere, as in tests, has none
}
