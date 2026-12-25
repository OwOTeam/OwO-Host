package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"owohost/internal/connlimit"
	"owohost/internal/entry"
	"owohost/internal/netcfg"
)

// fakeHost is a panel's listening part on a machine whose addresses the test changes. All of
// 127.0.0.0/8 can be opened, so 127.1.0.10 stands for an address that came up; missing ones are
// from a documentation range, which no host has.
type fakeHost struct {
	*listening
	srv *http.Server
}

func newFakeHost(t *testing.T, l *listening) *fakeHost {
	t.Helper()
	h := &fakeHost{listening: l}
	if l.port == 0 {
		l.port = freePort(t)
	}
	l.dataDir = t.TempDir()
	l.present = func() []netcfg.Address { return nil }
	ctx, cancel := context.WithCancel(context.Background())
	h.srv = newServer(ctx, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "panel") }), l.certificate)
	l.serve = func(ln net.Listener, secure bool) error {
		if secure {
			return h.srv.ServeTLS(ln, "", "")
		}
		return h.srv.Serve(ln)
	}
	t.Cleanup(func() { cancel(); h.srv.Close() })
	return h
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func (h *fakeHost) expect(t *testing.T, at time.Time, addresses, waiting string) {
	t.Helper()
	if err := h.check(at); err != nil {
		t.Fatal(err)
	}
	if s := h.state(); netcfg.Join(s.Addresses) != addresses || netcfg.Join(s.Waiting) != waiting {
		t.Fatalf("listening on %v, waiting for %v; want %q and %q", s.Addresses, s.Waiting, addresses, waiting)
	}
}

func lan(ip string) netcfg.Address { return netcfg.Address{IP: ip, Interface: "eno1"} }

func TestAutoFollowsTheLANAddress(t *testing.T) {
	now := time.Now()
	vmnet, wired, other := netcfg.Address{IP: "172.16.5.1", Virtual: true}, lan("192.168.1.10"), lan("192.168.1.20")
	none := netcfg.Address{IP: "127.0.0.1"}
	var f follower
	for i, step := range []struct {
		found netcfg.Address
		after time.Duration
		want  string
	}{
		{none, 0, "127.0.0.1"},
		{vmnet, 0, "127.0.0.1"}, // VMware starts first
		{vmnet, time.Minute, vmnet.IP},
		{wired, 5 * time.Second, wired.IP}, // then the network: at once
		{none, time.Hour, wired.IP},        // a cable out: the address may come back
		{none, time.Hour, wired.IP},
		{vmnet, time.Hour, wired.IP},
		{vmnet, time.Hour, wired.IP},
		{other, 5 * time.Second, wired.IP},
		{wired, 30 * time.Second, wired.IP}, // it was only a flicker
		{other, 50 * time.Second, wired.IP},
		{other, 50 * time.Second, wired.IP},
		{other, 10 * time.Second, other.IP},
	} {
		now = now.Add(step.after)
		if got := f.follow(step.found, now); got != step.want {
			t.Fatalf("step %d: %s, want %s", i, got, step.want)
		}
	}
}

func TestWantedAddressesAreOpenedOnceTheyAppear(t *testing.T) {
	port := freePort(t)
	h := newFakeHost(t, &listening{option: "127.0.0.1", port: port, chosen: []string{"127.0.0.1", "192.0.2.10"}, chosenPort: port})
	now := time.Now()
	h.expect(t, now, "127.0.0.1", "192.0.2.10") // one missing does not keep the panel off the other
	h.chosen = []string{"127.0.0.1", "127.1.0.10"}
	h.expect(t, now, "127.0.0.1,127.1.0.10", "")
	for _, host := range []string{"127.1.0.10", "192.0.2.10", "localhost"} {
		if !h.knows(host) {
			t.Error("refused:", host)
		}
	}
	if h.knows("attacker.example") {
		t.Error("any name is accepted")
	}
}

func TestAMissingChoiceFallsBackOnlyForAWhile(t *testing.T) {
	port, chosenPort := freePort(t), freePort(t)
	h := newFakeHost(t, &listening{option: "127.0.0.1", port: port, chosen: []string{"192.0.2.10"}, chosenPort: chosenPort})
	now := time.Now()
	h.expect(t, now, "127.0.0.1", "192.0.2.10")
	if s := h.state(); s.Port != port || s.WaitingPort != chosenPort {
		t.Fatalf("%+v", s)
	}
	get := func(url string) (string, error) {
		client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, Timeout: 3 * time.Second}
		res, err := client.Get(url)
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		return string(body), err
	}
	before := "http://127.0.0.1:" + strconv.Itoa(port)
	if body, err := get(before); body != "panel" {
		t.Fatal(err)
	}
	h.chosen = []string{"127.1.0.10"} // the network is up
	h.expect(t, now, "127.1.0.10", "")
	if body, err := get("http://127.1.0.10:" + strconv.Itoa(chosenPort)); body != "panel" {
		t.Fatal(err)
	}
	if _, err := get(before); err == nil {
		t.Fatal("the way out stays open after the chosen address is back")
	}
}

func TestAFixedAddressThatIsNotUpYet(t *testing.T) {
	h := newFakeHost(t, &listening{option: "192.0.2.10"})
	h.expect(t, time.Now(), "127.0.0.1", "192.0.2.10")
	if url, _ := h.self(); url != "" {
		t.Fatal("other panels are given an address that is not open:", url)
	}
	// A port that is taken is a mistake to report, not something to wait for.
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	busy := newFakeHost(t, &listening{option: "127.0.0.1", port: taken.Addr().(*net.TCPAddr).Port})
	if err := busy.check(time.Now()); err == nil {
		t.Fatal("started without any address")
	}
}

// A listener that breaks is opened again, and the panel goes on.
func TestABrokenListenerIsOpenedAgain(t *testing.T) {
	h := newFakeHost(t, &listening{option: "127.0.0.1"})
	h.expect(t, time.Now(), "127.0.0.1", "")
	h.mu.RLock()
	for _, ln := range h.open {
		ln.Close()
	}
	h.mu.RUnlock()
	for range 200 {
		if len(h.state().Addresses) == 0 {
			h.expect(t, time.Now(), "127.0.0.1", "")
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the broken listener still counts as open")
}

// A new address or a certificate near its end changes the certificate in place; other panels read
// the new fingerprint, and the key stays.
func TestTheCertificateChangesWhileRunning(t *testing.T) {
	h := newFakeHost(t, &listening{option: "127.0.0.1", names: []string{"panel.lan"}})
	now := time.Now()
	served := func() []byte {
		t.Helper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go h.srv.ServeTLS(ln, "", "")
		conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		return conn.ConnectionState().PeerCertificates[0].Raw
	}
	if err := h.certify([]string{"192.168.1.10"}, now); err != nil {
		t.Fatal(err)
	}
	first := h.certificate().Leaf
	if first.VerifyHostname("192.168.1.10") != nil || first.VerifyHostname("panel.lan") != nil || !slices.Equal(served(), first.Raw) {
		t.Fatal("the certificate does not fit")
	}
	h.certify([]string{"192.168.1.20"}, now)
	second := h.certificate().Leaf
	if second.VerifyHostname("192.168.1.20") != nil || !slices.Equal(served(), second.Raw) || string(second.RawSubjectPublicKeyInfo) != string(first.RawSubjectPublicKeyInfo) {
		t.Fatal("a new address needs a new certificate with the same key")
	}
	old := writeCertificate(t, h.dataDir, now.AddDate(0, 0, 5), "localhost", "127.0.0.1", "::1", "192.168.1.20", "panel.lan")
	h.certify([]string{"192.168.1.20"}, now.Add(certEvery))
	if third := h.certificate().Leaf; third.Equal(old) || third.NotAfter.Before(now.AddDate(1, 0, 0)) {
		t.Fatal("a certificate near its end is still served")
	}
	own := &tls.Certificate{Certificate: [][]byte{first.Raw}}
	h.own = own
	h.certify([]string{"192.168.1.30"}, now)
	if h.certificate() != own {
		t.Fatal("the administrator's certificate was replaced")
	}
}

// systemd shows a stop as failed when the panel exits with an error.
func TestStoppingEndsUnfinishedRequests(t *testing.T) {
	h := newFakeHost(t, &listening{option: "127.0.0.1"})
	h.expect(t, time.Now(), "127.0.0.1", "")
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(h.port)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	io.WriteString(conn, "POST /x HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\nhal") // and nothing more
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	finish(h.srv, 200*time.Millisecond)
	if time.Since(start) > 2*time.Second {
		t.Fatal("still waiting")
	}
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadAll(conn); err != nil && strings.Contains(err.Error(), "timeout") {
		t.Fatal("the request is still open")
	}
	if h.srv.IdleTimeout == 0 || h.srv.ReadTimeout != 0 || h.srv.WriteTimeout != 0 {
		t.Fatal("idle connections end, long requests do not")
	}
}

// Otherwise someone could choose an entry whose page then no longer opens.
func TestNoLoginEntryTakesAPageName(t *testing.T) {
	for _, page := range pages {
		if name := strings.Split(page, "/")[1]; entry.Check(name) == nil {
			t.Errorf("%s can be chosen as the login entry", name)
		}
	}
}

// The panel's own server closes connections over the limit and ends requests that stall.
func TestConnectionsAreLimitedAndStallsEnd(t *testing.T) {
	usual := connlimit.UsualStalls
	connlimit.UsualStalls = connlimit.Stalls{Write: 200 * time.Millisecond, Read: 200 * time.Millisecond}
	defer func() { connlimit.UsualStalls = usual }()
	h := newFakeHost(t, &listening{option: "127.0.0.1"})
	read := make(chan error, 1)
	h.srv.Handler = newServer(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		read <- err
		w.Write(make([]byte, 64<<20))
	}), nil).Handler
	h.expect(t, time.Now(), "127.0.0.1", "")
	dial := func() net.Conn {
		t.Helper()
		c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(h.port)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	closes := func(c net.Conn, within time.Duration) bool {
		c.SetReadDeadline(time.Now().Add(within))
		_, err := io.Copy(io.Discard, c)
		return !errors.Is(err, os.ErrDeadlineExceeded)
	}
	stalled := dial()
	io.WriteString(stalled, "POST /x HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\nhal") // and nothing more
	select {
	case err := <-read:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting for the body")
	}
	time.Sleep(time.Second) // nothing of the large answer is taken either
	if !closes(stalled, 5*time.Second) {
		t.Fatal("the stalled connection is still open")
	}
	var conns []net.Conn
	for range connlimit.Total {
		conns = append(conns, dial())
	}
	if closes(conns[len(conns)-1], 100*time.Millisecond) {
		t.Fatal("closed below the limit")
	}
	if !closes(dial(), 5*time.Second) {
		t.Fatal("a connection over the limit stays open")
	}
	if h.srv.HTTP2.MaxConcurrentStreams != 100 {
		t.Fatal("one HTTP/2 connection may carry", h.srv.HTTP2.MaxConcurrentStreams)
	}
}
