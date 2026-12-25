package httpapi

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"owohost/internal/entry"
	"owohost/internal/hostadmin"
	"owohost/internal/i18n"
	"owohost/internal/journal"
	"owohost/internal/netcfg"
	"owohost/internal/vmrestaccount"
	"owohost/internal/vmware"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test binary stands in for vmrest -C; the real one always writes the user's own account.
func TestMain(m *testing.M) {
	if out := os.Getenv("FAKE_VMREST_OUT"); out != "" {
		in := bufio.NewReader(os.Stdin)
		ask := func(prompt string) string {
			fmt.Print(prompt)
			line, _ := in.ReadString('\n')
			return strings.TrimRight(line, "\r\n")
		}
		user := ask("Username:")
		password := ask("New password:")
		ask("Retype new password:")
		os.WriteFile(out, []byte(user+" "+password), 0o600)
		fmt.Println("Credential updated successfully")
		return
	}
	// The assertions here quote the Chinese wording, which also checks that it stays as it was.
	i18n.SetDefault("zh-CN")
	os.Exit(m.Run())
}

func TestSystemSettingsNeedThePasswordAgain(t *testing.T) {
	home, data := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	vmrest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, _ := r.BasicAuth()
		if user != "panel" || password != "Probe-pw1x" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", vmware.Media)
		w.Write([]byte("[]"))
	}))
	defer vmrest.Close()
	client, err := vmware.New(vmrest.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	gate := testGate()
	record := journal.Open("")
	restarts := make(chan struct{}, 4)
	self, _ := os.Executable()
	out := filepath.Join(data, "fake-account")
	// The helper hears which ports to keep open.
	socket := filepath.Join(data, "helper.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	opened := make(chan string, 4)
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		opened <- r.Method + " " + r.URL.Path + " " + string(body)
		w.Write([]byte(`{"ports":[]}`))
	}))
	vmrestRestarts := 0
	heard := Listening{Addresses: []string{"127.0.0.1"}, Waiting: []string{}, Port: 47999, WaitingPort: 47999}
	system := &System{
		Gate: gate, Record: record, Choices: netcfg.Open(data), Listen: "127.0.0.1", BasePort: 47999,
		Listening: func() Listening { return heard },
		Entry:     entry.Off(), Helper: hostadmin.NewClient(socket),
		Restart: func() { restarts <- struct{}{} },
		VMRest:  client, Account: vmrestaccount.Open(data), Program: self, ProgramEnv: append(os.Environ(), "FAKE_VMREST_OUT="+out),
		// Never the real one: it would end the vmrest of a panel installed on this host.
		RestartVMRest: func() bool { vmrestRestarts++; return true },
	}
	mux := http.NewServeMux()
	RegisterSettings(mux, false)
	RegisterSystem(mux, system)
	server := httptest.NewServer(Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, Timeout: 60 * time.Second}

	call := func(method, path, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		res, err := browser.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var b strings.Builder
		bufio.NewReader(res.Body).WriteTo(&b)
		return res.StatusCode, b.String()
	}
	expect := func(status int, contains, method, path, body string) {
		t.Helper()
		if got, data := call(method, path, body); got != status || !strings.Contains(data, contains) {
			t.Fatalf("%s %s: %d %s", method, path, got, data)
		}
	}
	const create = `{"action":"create","username":"panel","password":"Probe-pw1x"}`

	expect(401, "loginRequired", "GET", "/api/v1/settings/vmrest", "")
	expect(200, "authenticated", "POST", "/api/v1/login", signIn)
	expect(403, "elevationRequired", "POST", "/api/v1/settings/vmrest", create)
	expect(403, "elevationRequired", "POST", "/api/v1/settings/listen", `{"addresses":["127.0.0.1"]}`)
	expect(200, `"status":"unauthorized"`, "GET", "/api/v1/settings/vmrest", "")
	expect(200, "ok", "POST", "/api/v1/elevate", `{"password":"long enough password"}`)

	expect(400, "complexity", "POST", "/api/v1/settings/vmrest", `{"action":"create","username":"panel","password":"short"}`)
	expect(200, `"status":""`, "POST", "/api/v1/settings/vmrest", create)
	if got, _ := os.ReadFile(out); string(got) != "panel Probe-pw1x" {
		t.Fatalf("vmrest -C got %q", got)
	}
	// An account that exists is replaced only when asked to.
	path, _ := vmrestaccount.ConfigPath()
	os.WriteFile(path, []byte("existing"), 0o600)
	expect(409, "exists", "POST", "/api/v1/settings/vmrest", create)
	expect(200, `"status":""`, "POST", "/api/v1/settings/vmrest", `{"action":"create","overwrite":true,"username":"panel","password":"Probe-pw1x"}`)
	if vmrestRestarts != 2 {
		t.Fatal("each new account needs vmrest to restart:", vmrestRestarts)
	}
	if status, body := call("GET", "/api/v1/settings/vmrest", ""); status != 200 || strings.Contains(body, "Probe-pw1x") {
		t.Fatal("the password must never be sent back", body)
	}

	// Addresses this host does not have, "all addresses", or one bad address among good ones are
	// refused, and nothing restarts.
	for _, bad := range []string{`{"addresses":["0.0.0.0"]}`, `{"addresses":["8.8.8.8"]}`, `{"addresses":["10.255.255.254"]}`, `{"addresses":["127.0.0.1","8.8.8.8"]}`, `{"addresses":["127.0.0.1","fe80::1"]}`} {
		expect(400, "invalid", "POST", "/api/v1/settings/listen", bad)
	}
	expect(409, "unchanged", "POST", "/api/v1/settings/listen", `{"addresses":["127.0.0.1"]}`)
	expect(409, "unchanged", "POST", "/api/v1/settings/listen", `{"addresses":["127.0.0.1"],"port":47999}`)
	// Ports the panel's user may not open, or that are taken, are refused too.
	expect(400, "port", "POST", "/api/v1/settings/listen", `{"port":80}`)
	expect(400, "port", "POST", "/api/v1/settings/listen", `{"port":70000}`)
	taken, _ := net.Listen("tcp", "127.0.0.1:0")
	defer taken.Close()
	expect(409, "unavailable", "POST", "/api/v1/settings/listen", fmt.Sprintf(`{"port":%d}`, taken.Addr().(*net.TCPAddr).Port))
	if len(restarts) != 0 {
		t.Fatal("a refused change restarted the panel")
	}
	// A free port goes on trial: the firewall opens both, the page gets the new address, and the
	// panel restarts there.
	free, _ := net.Listen("tcp", "127.0.0.1:0")
	port := free.Addr().(*net.TCPAddr).Port
	free.Close()
	expect(200, fmt.Sprintf(`"url":"http://127.0.0.1:%d"`, port), "POST", "/api/v1/settings/listen", fmt.Sprintf(`{"port":%d}`, port))
	if got := <-opened; got != fmt.Sprintf(`PUT /v1/firewall/panel-ports {"ports":[47999,%d]}`, port) {
		t.Fatal(got)
	}
	select {
	case <-restarts:
	case <-time.After(3 * time.Second):
		t.Fatal("the panel did not restart on the new port")
	}
	if c := system.Choices.Load(); c == nil || c.Port != port || !c.Pending() {
		t.Fatalf("%+v", c)
	}
	// Answering at the old port, or at another address than the chosen one, proves nothing yet.
	expect(409, "notYet", "POST", "/api/v1/settings/listen/confirm", "")
	heard = Listening{Addresses: []string{"192.0.2.1"}, Waiting: []string{"127.0.0.1"}, Port: port, WaitingPort: port}
	expect(409, "notYet", "POST", "/api/v1/settings/listen/confirm", "")
	if c := system.Choices.Load(); c == nil || !c.Pending() {
		t.Fatalf("%+v", c)
	}
	heard = Listening{Addresses: []string{"127.0.0.1"}, Waiting: []string{}, Port: port, WaitingPort: port}
	expect(200, "ok", "POST", "/api/v1/settings/listen/confirm", "")
	if c := system.Choices.Load(); c == nil || c.Pending() {
		t.Fatalf("%+v", c)
	}
	<-opened
	// Nothing is on trial any more, so taking it back restarts nothing.
	expect(200, "ok", "POST", "/api/v1/settings/listen/revert", "")
	select {
	case <-restarts:
		t.Fatal("everyone was signed out for nothing")
	case <-time.After(1200 * time.Millisecond):
	}
	for _, e := range record.Recent("", 50) {
		if strings.Contains(e.Detail, "Probe-pw1x") {
			t.Fatal("no password in the journal")
		}
	}
}

// A busy helper must not keep the panel from starting, and what it hears stays in order.
func TestStartingDoesNotWaitForTheHelper(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "helper.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	heard, release := make(chan string, 2), make(chan struct{})
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		heard <- string(body)
		<-release
		w.Write([]byte(`{}`))
	}))
	s := &System{Choices: netcfg.Open(t.TempDir()), Listen: "127.0.0.1", BasePort: 47998, Helper: hostadmin.NewClient(socket),
		Listening: func() Listening { return Listening{Port: 47999, WaitingPort: 47999} }}
	started := make(chan struct{})
	go func() {
		s.ScheduleRevert()
		close(started)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the panel waits for the helper")
	}
	// The -port one stays open too: the panel goes back to it when the chosen address disappears.
	if got := <-heard; got != `{"ports":[47999,47998]}` {
		t.Fatal(got)
	}
	next := make(chan struct{})
	go func() {
		s.keepOpen(47999, 48000)
		close(next)
	}()
	select {
	case got := <-heard:
		t.Fatal("a later message must not overtake the first: ", got)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	<-next
}
