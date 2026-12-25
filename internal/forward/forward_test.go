package forward

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// openTest returns a manager that may forward to the loopback, where the tests' targets are.
func openTest(t *testing.T, dir string, sockets func(string) []Socket) *Manager {
	t.Helper()
	m, err := Open(Options{Dir: dir, Sockets: sockets, Target: func(netip.Addr) string { return "" }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

func freePort(t *testing.T, network string) int {
	t.Helper()
	if network == "udp" {
		pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer pc.Close()
		return pc.LocalAddr().(*net.UDPAddr).Port
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// echoTCP sends back everything once the client has finished sending, so half-closing matters.
func echoTCP(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				data, _ := io.ReadAll(c)
				c.Write(append([]byte("echo:"), data...))
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func rule(protocol string, listen, target int) Rule {
	return Rule{Name: "test", Protocol: protocol, ListenIP: "127.0.0.1", ListenPort: listen, TargetIP: "127.0.0.1", TargetPort: target}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("never happened: " + what)
}

func dialRule(t *testing.T, r Rule) net.Conn {
	t.Helper()
	c, err := net.Dial(r.Protocol, r.listen())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(5 * time.Second))
	return c
}

func TestTCPForwardCountsBothWays(t *testing.T) {
	dir := t.TempDir()
	m := openTest(t, dir, nil)
	r, _, code := m.Add(t.Context(), rule("tcp", freePort(t, "tcp"), echoTCP(t)), false)
	if code != "" {
		t.Fatal(code)
	}
	payload := bytes.Repeat([]byte("x"), 200_000)
	c := dialRule(t, r)
	c.Write(payload)
	eventually(t, "connection listed", func() bool {
		s := m.List()[0]
		return s.Active == 1 && s.Clients[0].Address == c.LocalAddr().String() && s.Clients[0].Up == int64(len(payload))
	})
	c.(*net.TCPConn).CloseWrite()
	got, err := io.ReadAll(c)
	if err != nil || !bytes.Equal(got, append([]byte("echo:"), payload...)) {
		t.Fatalf("%d bytes back, %v", len(got), err)
	}
	eventually(t, "connection gone", func() bool { return m.List()[0].Active == 0 })
	s := m.List()[0]
	if s.Up != 200_000 || s.Down != 200_005 || s.Connections != 1 || s.ListenCode != "" || s.ListeningSince == nil || s.TargetCode != "" || s.LastActiveAt == nil {
		t.Fatalf("%+v", s)
	}
	// The rule and its totals survive a restart of the panel.
	m.Close()
	if c, err := net.Dial("tcp", r.listen()); err == nil {
		c.Close()
		t.Fatal("the port must be free after Close")
	}
	again := openTest(t, dir, nil).List()
	if len(again) != 1 || again[0].Rule != r || again[0].Up != 200_000 || again[0].Connections != 1 || again[0].ListeningSince == nil {
		t.Fatalf("%+v", again)
	}
}

// echoUDP sends every packet back, except "quiet" and the probe's empty ones.
func echoUDP(t *testing.T) int {
	t.Helper()
	target, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { target.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := target.ReadFrom(buf)
			if err != nil {
				return
			}
			if n > 0 && string(buf[:n]) != "quiet" {
				target.WriteTo(append([]byte("re:"), buf[:n]...), from)
			}
		}
	}()
	return target.LocalAddr().(*net.UDPAddr).Port
}

// This host may get the address of a target later, or the file of rules may name another one.
func TestATargetThatIsNoLongerAllowedIsNotUsed(t *testing.T) {
	for _, protocol := range []string{"tcp", "udp"} {
		dir := t.TempDir()
		var own atomic.Bool
		m, err := Open(Options{Dir: dir, Target: func(netip.Addr) string {
			if own.Load() {
				return CodeOwnAddress
			}
			return ""
		}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Close)
		target, reached := countingTarget(t, protocol)
		r, _, code := m.Add(t.Context(), rule(protocol, freePort(t, protocol), target), true)
		if code != "" {
			t.Fatal(code)
		}
		ask := func() {
			c := dialRule(t, r)
			c.Write([]byte("hello"))
			c.Close()
		}
		ask()
		eventually(t, protocol+" reaches the target", func() bool { return reached.Load() > 0 })
		own.Store(true)
		before := reached.Load()
		ask()
		eventually(t, protocol+" says why", func() bool { s := m.List()[0]; return s.TargetCode == CodeOwnAddress && s.Failed == 1 })
		if code := m.Probe(t.Context(), r.ID); code != CodeOwnAddress {
			t.Fatal(code)
		}
		if reached.Load() != before {
			t.Fatal("the target was still used")
		}
		// It works again once the address is somebody else's.
		own.Store(false)
		if code := m.Probe(t.Context(), r.ID); code == CodeOwnAddress {
			t.Fatal(code)
		}
		ask()
		eventually(t, protocol+" reaches the target again", func() bool { return reached.Load() > before })
	}
}

// countingTarget counts what arrives with content: a probe of the panel brings none.
func countingTarget(t *testing.T, protocol string) (port int, reached *atomic.Int64) {
	t.Helper()
	reached = new(atomic.Int64)
	if protocol == "udp" {
		pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pc.Close() })
		go func() {
			buf := make([]byte, 100)
			for {
				n, _, err := pc.ReadFrom(buf)
				if err != nil {
					return
				}
				if n > 0 {
					reached.Add(1)
				}
			}
		}()
		return pc.LocalAddr().(*net.UDPAddr).Port, reached
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if n, _ := c.Read(make([]byte, 100)); n > 0 {
					reached.Add(1)
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, reached
}

func TestUDPForwardKeepsClientsApart(t *testing.T) {
	port := echoUDP(t)
	m := openTest(t, t.TempDir(), nil)
	r, check, code := m.Add(t.Context(), rule("udp", freePort(t, "udp"), port), false)
	if code != "" || check.Target != CodeUnknown {
		t.Fatalf("%q %+v", code, check)
	}
	a, b := dialRule(t, r), dialRule(t, r)
	for _, x := range []struct {
		c    net.Conn
		text string
	}{{a, "one"}, {b, "two"}, {a, "three"}} {
		x.c.Write([]byte(x.text))
		buf := make([]byte, 100)
		n, err := x.c.Read(buf)
		if err != nil || string(buf[:n]) != "re:"+x.text {
			t.Fatalf("%q %v", buf[:n], err)
		}
	}
	time.Sleep(udpAnswer + 100*time.Millisecond) // the first probe ends by now and must not undo what the answers showed
	s := m.List()[0]
	if s.Active != 2 || s.Connections != 2 || s.Up != 11 || s.Down != 20 || s.TargetCode != "" {
		t.Fatalf("%+v", s)
	}
}

func TestCheckFindsWhatIsInTheWay(t *testing.T) {
	busy := echoTCP(t)
	m := openTest(t, t.TempDir(), func(string) []Socket { return []Socket{{"127.0.0.1", busy, "nginx"}} })
	c, code := m.Check(t.Context(), rule("tcp", busy, busy))
	if code != "" || c.Listen != CodePortInUse || c.Process != "nginx" || c.Target != "" {
		t.Fatalf("%q %+v", code, c)
	}
	// Both TCP and UDP notice a target port without a service.
	for _, protocol := range []string{"tcp", "udp"} {
		c, code = m.Check(t.Context(), rule(protocol, freePort(t, protocol), freePort(t, protocol)))
		if code != "" || c.Listen != "" || c.Target != CodeClosed {
			t.Fatalf("%s: %q %+v", protocol, code, c)
		}
	}
	// A check keeps nothing, not even the port.
	if len(m.List()) != 0 {
		t.Fatal("a check must not add a rule")
	}
	if _, _, code := m.Add(t.Context(), rule("tcp", busy, busy), true); code != CodePortInUse {
		t.Fatalf("force must not pass a busy port: %q", code)
	}
}

// Windows binds 0.0.0.0 over a busy specific address, so the system's table has the last word.
func TestSocketTableRefusesOverlap(t *testing.T) {
	port := freePort(t, "tcp")
	m := openTest(t, t.TempDir(), func(string) []Socket { return []Socket{{"192.168.7.7", port, "other"}} })
	r := rule("tcp", port, echoTCP(t))
	r.ListenIP = "0.0.0.0"
	if c, _ := m.Check(t.Context(), r); c.Listen != CodePortInUse || c.Process != "other" {
		t.Fatalf("%+v", c)
	}
	r.ListenIP = "127.0.0.1"
	if c, _ := m.Check(t.Context(), r); c.Listen != "" {
		t.Fatalf("another address is not in the way: %+v", c)
	}
}

func TestAddAsksBeforeADeadTarget(t *testing.T) {
	m := openTest(t, t.TempDir(), nil)
	r := rule("tcp", freePort(t, "tcp"), freePort(t, "tcp"))
	if _, _, code := m.Add(t.Context(), r, false); code != CodeClosed {
		t.Fatalf("%q", code)
	}
	if _, _, code := m.Add(t.Context(), r, true); code != "" {
		t.Fatalf("%q", code)
	}
	wide := r
	wide.ListenIP = "0.0.0.0"
	if _, _, code := m.Add(t.Context(), wide, true); code != CodeDuplicate {
		t.Fatalf("%q", code)
	}
	// A client is turned away and counted; the page shows why.
	c := dialRule(t, r)
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("nothing should answer")
	}
	eventually(t, "failure counted", func() bool { s := m.List()[0]; return s.Failed == 1 && s.TargetCode == CodeClosed && s.Active == 0 })
}

func TestDisableEndsConnectionsAndFreesThePort(t *testing.T) {
	m := openTest(t, t.TempDir(), nil)
	r, _, code := m.Add(t.Context(), rule("tcp", freePort(t, "tcp"), echoTCP(t)), false)
	if code != "" {
		t.Fatal(code)
	}
	c := dialRule(t, r)
	c.Write([]byte("hello"))
	eventually(t, "connected", func() bool { return m.List()[0].Up == 5 })
	if _, _, code := m.Enable(r.ID, false); code != "" {
		t.Fatal(code)
	}
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("the connection should have ended")
	}
	ln, err := net.Listen("tcp4", r.listen())
	if err != nil {
		t.Fatal("the port should be free:", err)
	}
	if s := m.List()[0]; s.Enabled || s.Active != 0 || s.Up != 5 {
		t.Fatalf("%+v", s)
	}
	// Someone else took the port meanwhile.
	if _, _, code := m.Enable(r.ID, true); code != CodePortInUse || m.List()[0].Enabled {
		t.Fatalf("%q", code)
	}
	ln.Close()
	if _, _, code := m.Enable(r.ID, true); code != "" {
		t.Fatalf("%q", code)
	}
	if _, code := m.Remove(r.ID); code != "" || len(m.List()) != 0 {
		t.Fatalf("%q", code)
	}
	if _, code := m.Remove(r.ID); code != CodeNotFound {
		t.Fatalf("%q", code)
	}
}

// A port taken at startup is reported, and used as soon as it is free.
func TestListenIsTriedAgain(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	it := &item{rule: rule("tcp", ln.Addr().(*net.TCPAddr).Port, echoTCP(t))}
	_, code := open(it.rule)
	if code != CodePortInUse {
		t.Fatalf("%q", code)
	}
	r := &relay{allow: func(netip.Addr) string { return "" }, limits: usualLimits, rule: it.rule, totals: &it.totals, now: time.Now, retry: 20 * time.Millisecond, recheck: time.Hour, done: make(chan struct{}), listenCode: code, conns: map[*conn]struct{}{}}
	ctx, cancel := context.WithCancel(t.Context())
	go r.run(ctx, nil)
	ln.Close()
	eventually(t, "listening", func() bool { var s Status; r.describe(&s); return s.ListenCode == "" && s.ListeningSince != nil })
	cancel()
	<-r.done
}

func TestConnectionLimit(t *testing.T) {
	r := &relay{allow: func(netip.Addr) string { return "" }, limits: usualLimits, totals: &totals{}, now: time.Now, conns: map[*conn]struct{}{}}
	a, b, c := netip.MustParseAddrPort("10.0.0.1:1"), netip.MustParseAddrPort("10.0.0.2:1"), netip.MustParseAddrPort("10.0.0.3:1")
	for _, client := range []netip.AddrPort{a, b} {
		for range 256 {
			if r.enter(client) == nil {
				t.Fatal("refused below the limit")
			}
		}
		if r.enter(client) != nil {
			t.Fatal("one address must not take more than its share")
		}
	}
	if r.enter(c) != nil || r.totals.refused.Load() != 3 {
		t.Fatal("the limit must hold")
	}
}

func TestRuleValidation(t *testing.T) {
	own := []netip.Prefix{netip.MustParsePrefix("192.168.0.5/24"), netip.MustParsePrefix("10.8.0.1/32"), netip.MustParsePrefix("127.0.0.1/8")}
	for ip, want := range map[string]string{
		"192.168.0.20":    "",
		"172.16.4.4":      "", // routed, not connected
		"fd00::20":        "",
		"192.168.0.5":     CodeOwnAddress,
		"10.8.0.1":        CodeOwnAddress,
		"192.168.0.0":     CodeTargetAddress,
		"192.168.0.255":   CodeTargetAddress,
		"127.0.0.1":       CodeTargetAddress,
		"169.254.169.254": CodeTargetAddress,
		"8.8.8.8":         CodeTargetAddress,
		"0.0.0.0":         CodeTargetAddress,
		"224.0.0.1":       CodeTargetAddress,
	} {
		if got := CheckTarget(netip.MustParseAddr(ip), own); got != want {
			t.Errorf("target %s: %q, want %q", ip, got, want)
		}
	}
	for ip, want := range map[string]string{"0.0.0.0": "", "127.0.0.1": "", "192.168.0.5": "", "fd00::5": "", "203.0.113.4": CodeListenAddress, "::": CodeListenAddress} {
		if got := CheckListen(netip.MustParseAddr(ip)); got != want {
			t.Errorf("listen %s: %q, want %q", ip, got, want)
		}
	}
	for _, change := range []func(*Rule){
		func(r *Rule) { r.Protocol = "sctp" },
		func(r *Rule) { r.ListenPort = 0 },
		func(r *Rule) { r.TargetPort = 65536 },
		func(r *Rule) { r.Name = "a\nb" },
		func(r *Rule) { r.Name = strings.Repeat("长", 61) },
	} {
		r := rule("tcp", 1000, 1000)
		change(&r)
		if r.normalize() != CodeInvalid {
			t.Errorf("accepted %+v", r)
		}
	}
}

func TestDamagedRulesAreReported(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "forwards.json"), []byte("{"), 0o600)
	if _, err := Open(Options{Dir: dir}); err == nil {
		t.Fatal("a damaged file must not read as no rules")
	}
}

// limited is openTest with other limits, which have to be there before a rule starts.
func limited(t *testing.T, change func(*limits)) *Manager {
	t.Helper()
	m := openTest(t, t.TempDir(), nil)
	change(&m.limits)
	return m
}

// serveTCP answers every connection with handle.
func serveTCP(t *testing.T, handle func(*net.TCPConn)) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go handle(c.(*net.TCPConn))
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// A target that never closes keeps its place only while data still comes from it.
func TestTCPForwardEndsAfterOneSideHasLeft(t *testing.T) {
	t.Parallel()
	const linger = 400 * time.Millisecond
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	for name, target := range map[string]func(*net.TCPConn){
		"silent": func(*net.TCPConn) {},
		"unread": func(c *net.TCPConn) { // sends more than a client that reads nothing can take
			for c.SetWriteDeadline(time.Now().Add(20*time.Second)) == nil {
				if _, err := c.Write(make([]byte, 1<<20)); err != nil {
					return
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := limited(t, func(l *limits) { l.linger = linger })
			port := serveTCP(t, func(c *net.TCPConn) {
				defer c.Close()
				target(c)
				<-stop
			})
			r, _, code := m.Add(t.Context(), rule("tcp", freePort(t, "tcp"), port), true)
			if code != "" {
				t.Fatal(code)
			}
			c := dialRule(t, r).(*net.TCPConn)
			c.Write([]byte("x"))
			eventually(t, "connection counted", func() bool { return m.List()[0].Up == 1 })
			time.Sleep(linger + linger/2)
			if m.List()[0].Active != 1 {
				t.Fatal("a connection that is open both ways may stay silent")
			}
			c.CloseWrite()
			eventually(t, "connection gone", func() bool { return m.List()[0].Active == 0 })
		})
	}
}

// A client that has finished sending still gets an answer that takes much longer than linger.
func TestTCPForwardKeepsALongAnswer(t *testing.T) {
	t.Parallel()
	const linger, parts = 400 * time.Millisecond, 12
	m := limited(t, func(l *limits) { l.linger = linger })
	port := serveTCP(t, func(c *net.TCPConn) {
		defer c.Close()
		io.Copy(io.Discard, c)
		for range parts {
			time.Sleep(linger / 4)
			c.Write([]byte("part"))
		}
	})
	r, _, code := m.Add(t.Context(), rule("tcp", freePort(t, "tcp"), port), true)
	if code != "" {
		t.Fatal(code)
	}
	c := dialRule(t, r).(*net.TCPConn)
	c.CloseWrite()
	if got, err := io.ReadAll(c); err != nil || len(got) != parts*len("part") {
		t.Fatalf("%q %v", got, err)
	}
}

// One address cannot take every place of a rule.
func TestTCPForwardLimitsEachClient(t *testing.T) {
	t.Parallel()
	m := limited(t, func(l *limits) { l.connections, l.perClient = 5, 3 })
	r, _, code := m.Add(t.Context(), rule("tcp", freePort(t, "tcp"), echoTCP(t)), false)
	if code != "" {
		t.Fatal(code)
	}
	from := func(ip string) (net.Conn, bool) {
		t.Helper()
		d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(ip)}}
		c, err := d.Dial("tcp", r.listen())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		c.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
		_, err = c.Read(make([]byte, 1))
		return c, errors.Is(err, os.ErrDeadlineExceeded) // the others are closed at once
	}
	var first net.Conn
	for i, x := range []struct {
		ip   string
		open bool
	}{{"127.0.0.1", true}, {"127.0.0.1", true}, {"127.0.0.1", true}, {"127.0.0.1", false}, {"127.0.0.2", true}, {"127.0.0.3", true}, {"127.0.0.4", false}} {
		c, open := from(x.ip)
		if open != x.open {
			t.Fatalf("connection %d from %s: open %v", i, x.ip, open)
		}
		if i == 0 {
			first = c
		}
	}
	if s := m.List()[0]; s.Active != 5 || s.Refused != 2 {
		t.Fatalf("%+v", s)
	}
	first.Close()
	eventually(t, "a place is free", func() bool { return m.List()[0].Active == 4 })
	if _, open := from("127.0.0.1"); !open {
		t.Fatal("the place was not given back")
	}
}

// udpClient sends through the rule from its own port of ip, and ask waits for the answer.
type udpClient struct {
	*testing.T
	net.Conn
}

func dialUDP(t *testing.T, r Rule, ip string) udpClient {
	t.Helper()
	d := net.Dialer{LocalAddr: &net.UDPAddr{IP: net.ParseIP(ip)}}
	c, err := d.Dial("udp4", r.listen())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return udpClient{t, c}
}

func (c udpClient) ask(text string) {
	c.Helper()
	c.Write([]byte(text))
	buf := make([]byte, 100)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, err := c.Read(buf); err != nil || string(buf[:n]) != "re:"+text {
		c.Fatalf("%q %v", buf[:n], err)
	}
}

func clients(m *Manager) (out []string) {
	for _, c := range m.List()[0].Clients {
		out = append(out, c.Address)
	}
	slices.Sort(out)
	return out
}

func sameClients(m *Manager, want ...udpClient) bool {
	var addresses []string
	for _, c := range want {
		addresses = append(addresses, c.LocalAddr().String())
	}
	slices.Sort(addresses)
	return slices.Equal(clients(m), addresses)
}

// One question with its answer gives its place back early; everything else keeps the usual time.
func TestUDPForwardEndsAnsweredQuestionsEarly(t *testing.T) {
	t.Parallel()
	const answered = 300 * time.Millisecond
	m := limited(t, func(l *limits) { l.answered, l.idle = answered, 4*answered })
	r, _, code := m.Add(t.Context(), rule("udp", freePort(t, "udp"), echoUDP(t)), true)
	if code != "" {
		t.Fatal(code)
	}
	once, twice, quiet := dialUDP(t, r, "127.0.0.1"), dialUDP(t, r, "127.0.0.1"), dialUDP(t, r, "127.0.0.1")
	once.ask("a")
	twice.ask("a")
	twice.ask("b")
	quiet.Write([]byte("quiet"))
	eventually(t, "three clients", func() bool { return sameClients(m, once, twice, quiet) })
	eventually(t, "the question ended, the others go on", func() bool { return sameClients(m, twice, quiet) })
	once.ask("again") // the same port may come back
	eventually(t, "all ended", func() bool { return m.List()[0].Active == 0 })
}

// A new client always gets a place: its address gives up its own oldest one when it has its share,
// otherwise the one that was silent longest goes.
func TestUDPForwardMakesRoomForNewClients(t *testing.T) {
	t.Parallel()
	m := limited(t, func(l *limits) { l.connections, l.perClient = 4, 3 })
	r, _, code := m.Add(t.Context(), rule("udp", freePort(t, "udp"), echoUDP(t)), true)
	if code != "" {
		t.Fatal(code)
	}
	other := dialUDP(t, r, "127.0.0.2")
	other.ask("first of all")
	var own []udpClient
	for range 3 {
		c := dialUDP(t, r, "127.0.0.1")
		c.ask("x")
		own = append(own, c)
	}
	own[0].ask("still here") // so own[1] is the oldest of this address
	fourth := dialUDP(t, r, "127.0.0.1")
	fourth.ask("x")
	eventually(t, "its own oldest one goes", func() bool { return sameClients(m, other, own[0], own[2], fourth) })
	third := dialUDP(t, r, "127.0.0.3")
	third.ask("x")
	eventually(t, "the oldest of all goes", func() bool { return sameClients(m, own[0], own[2], fourth, third) })
	if s := m.List()[0]; s.Refused != 0 || s.Connections != 6 {
		t.Fatalf("%+v", s)
	}
}
