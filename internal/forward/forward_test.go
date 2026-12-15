package forward

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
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

func TestUDPForwardKeepsClientsApart(t *testing.T) {
	target, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := target.ReadFrom(buf)
			if err != nil {
				return
			}
			if n > 0 { // the probe's packet is empty
				target.WriteTo(append([]byte("re:"), buf[:n]...), from)
			}
		}
	}()
	m := openTest(t, t.TempDir(), nil)
	r, check, code := m.Add(t.Context(), rule("udp", freePort(t, "udp"), target.LocalAddr().(*net.UDPAddr).Port), false)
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
	r := &relay{rule: it.rule, totals: &it.totals, now: time.Now, retry: 20 * time.Millisecond, recheck: time.Hour, done: make(chan struct{}), listenCode: code, conns: map[*conn]struct{}{}}
	ctx, cancel := context.WithCancel(t.Context())
	go r.run(ctx, nil)
	ln.Close()
	eventually(t, "listening", func() bool { var s Status; r.describe(&s); return s.ListenCode == "" && s.ListeningSince != nil })
	cancel()
	<-r.done
}

func TestConnectionLimit(t *testing.T) {
	r := &relay{totals: &totals{}, now: time.Now, conns: map[*conn]struct{}{}}
	for range maxConnections {
		if r.enter("a") == nil {
			t.Fatal("refused below the limit")
		}
	}
	if r.enter("b") != nil || r.totals.refused.Load() != 1 {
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
