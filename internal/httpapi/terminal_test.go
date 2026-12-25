package httpapi

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"golang.org/x/crypto/ssh"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"owohost/internal/connections"
	"owohost/internal/entry"
	"owohost/internal/journal"
	"owohost/internal/shell"
	"owohost/internal/sshkeys"
	"owohost/internal/terminal"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestTerminalNeedsThePasswordAgainAndStaysWithItsOwner(t *testing.T) {
	gate := testGate()
	record := journal.Open("")
	data := t.TempDir()
	table := terminal.NewTable(TerminalOwner(gate), ClosedFunc(record))
	mux := http.NewServeMux()
	RegisterSettings(mux, true)
	RegisterTerminal(mux, &Terminal{
		Gate: gate, Table: table, Record: record,
		Connections: connections.Open(data), Keys: sshkeys.OpenStore(data),
		KnownHosts: filepath.Join(data, "known_hosts"), Authorized: filepath.Join(data, "authorized_keys"),
	})
	server := httptest.NewServer(Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()

	login := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar}
		res, err := c.Post(server.URL+"/api/v1/login", "", strings.NewReader(signIn))
		if err != nil || res.StatusCode != 200 {
			t.Fatal("login", err)
		}
		return c
	}
	call := func(c *http.Client, method, path, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	admin := login()
	shells := shell.Detect()
	open := `{"target":"` + shells[0].ID + `","cols":100,"rows":30}`

	if status, body := call(admin, "POST", "/api/v1/terminal/sessions", open); status != 403 || body["error"] != "elevationRequired" {
		t.Fatalf("signing in is not enough to open a terminal: %d %v", status, body)
	}
	if status, _ := call(admin, "POST", "/api/v1/elevate", `{"password":"guess"}`); status != 403 {
		t.Fatal("a wrong password does not unlock", status)
	}
	if status, _ := call(admin, "POST", "/api/v1/elevate", `{"password":"long enough password"}`); status != 200 {
		t.Fatal(status)
	}
	status, body := call(admin, "POST", "/api/v1/terminal/sessions", open)
	if status != 201 {
		t.Fatalf("%d %v", status, body)
	}
	id := body["id"].(string)
	ioPath := "/api/v1/terminal/sessions/" + id + "/io"
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + ioPath

	// Another site cannot attach, even with the cookie.
	_, res, err := websocket.Dial(context.Background(), wsURL, &websocket.DialOptions{
		HTTPClient: admin, HTTPHeader: http.Header{"Origin": {"https://attacker.example"}},
	})
	if err == nil || res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("a cross-site upgrade must be refused: %v", err)
	}
	// Another login cannot attach to this terminal.
	if _, res, err := websocket.Dial(context.Background(), wsURL, &websocket.DialOptions{HTTPClient: login()}); err == nil || res.StatusCode != 404 {
		t.Fatal("another login reached this terminal", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	u, _ := url.Parse(server.URL)
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPClient: admin, HTTPHeader: http.Header{"Origin": {u.String()}}})
	if err != nil {
		t.Fatal(err)
	}
	conn.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":120,"rows":40}`))
	conn.Write(ctx, websocket.MessageBinary, []byte("echo owo-$((6*7))-ok\r"))
	if strings.Contains(shells[0].Path, "cmd.exe") || strings.Contains(strings.ToLower(shells[0].Path), "powershell") || strings.Contains(shells[0].Path, "pwsh") {
		conn.Write(ctx, websocket.MessageBinary, []byte("echo owo-42-ok\r"))
	}
	var seen strings.Builder
	for !strings.Contains(seen.String(), "owo-42-ok") {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("no echo: %v %q", err, seen.String())
		}
		seen.Write(data)
	}

	// Signing out ends the terminal at the next sweep.
	call(admin, "POST", "/api/v1/logout", "")
	table.Sweep()
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			break
		}
	}
	log := record.Recent("", 50)
	var opened, closed bool
	for _, e := range log {
		opened = opened || (e.Kind == "terminal" && e.Action == "open" && e.Result == "ok")
		closed = closed || (e.Kind == "terminal" && e.Action == "close" && e.Result == "signedOut")
		if strings.Contains(e.Detail+e.VM, "owo-") {
			t.Fatal("the journal must not hold what was typed")
		}
	}
	if !opened || !closed {
		t.Fatalf("opening and closing are recorded: %+v", log)
	}
}

// A connection may use a key that stays in ~/.ssh. An encrypted one asks for its passphrase.
func TestConnectionsCanUseTheHostsKeys(t *testing.T) {
	gate := testGate()
	record := journal.Open("")
	data, sshDir := t.TempDir(), t.TempDir()
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	locked, err := ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte("open sesame"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "deploy"), pem.EncodeToMemory(locked), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterTerminal(mux, &Terminal{
		Gate: gate, Table: terminal.NewTable(TerminalOwner(gate), ClosedFunc(record)), Record: record,
		Connections: connections.Open(data), Keys: sshkeys.OpenStore(data),
		KnownHosts: filepath.Join(data, "known_hosts"), Authorized: filepath.Join(sshDir, "authorized_keys"),
	})
	server := httptest.NewServer(Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	call := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	if status, _ := call("GET", "/api/v1/keys", ""); status != 401 {
		t.Fatal("the keys need a login", status)
	}
	call("POST", "/api/v1/login", signIn)
	call("POST", "/api/v1/elevate", `{"password":"long enough password"}`)

	_, keys := call("GET", "/api/v1/keys", "")
	listed, _ := keys["hostKeys"].([]any)
	if len(listed) != 1 || listed[0].(map[string]any)["id"] != "host:deploy" {
		t.Fatalf("%v", keys["hostKeys"])
	}
	if raw, _ := json.Marshal(keys); strings.Contains(string(raw), "PRIVATE KEY") {
		t.Fatal("private keys are never served")
	}
	connection := func(keyID string) (int, map[string]any) {
		return call("POST", "/api/v1/connections", `{"name":"vm","kind":"ssh","host":"127.0.0.1","port":1,"user":"a","auth":"key","keyId":"`+keyID+`"}`)
	}
	for _, id := range []string{"host:gone", "host:../deploy", "host:"} {
		if status, body := connection(id); status != 400 || body["error"] != "keyMissing" {
			t.Fatalf("%s: %d %v", id, status, body)
		}
	}
	status, saved := connection("host:deploy")
	if status != 200 {
		t.Fatalf("%d %v", status, saved)
	}
	open := func(extra string) (int, map[string]any) {
		return call("POST", "/api/v1/terminal/sessions", `{"target":"`+saved["id"].(string)+`","cols":80,"rows":24`+extra+`}`)
	}
	if _, body := open(""); body["error"] != "passphraseRequired" {
		t.Fatal(body)
	}
	if _, body := open(`,"passphrase":"guess"`); body["error"] != "badPassphrase" {
		t.Fatal(body)
	}
	// Unlocked, it goes on to connect; nothing listens on port 1.
	if _, body := open(`,"passphrase":"open sesame"`); body["error"] != "unreachable" {
		t.Fatal(body)
	}
	for _, entry := range record.Recent("vm", 20) {
		if strings.Contains(entry.Detail+entry.Result, "sesame") {
			t.Fatal("the passphrase must not be recorded")
		}
	}
}

// deafShell is a shell whose program never reads its input.
type deafShell struct{ closed chan struct{} }

func (s deafShell) Read([]byte) (int, error)  { <-s.closed; return 0, io.EOF }
func (s deafShell) Write([]byte) (int, error) { <-s.closed; return 0, io.ErrClosedPipe }
func (s deafShell) Resize(int, int) error     { return nil }
func (s deafShell) Close() error              { close(s.closed); return nil }

// Typing into a program that does not read keeps neither the terminal's place nor the connection.
func TestTerminalEndsAlthoughItsProgramDoesNotRead(t *testing.T) {
	gate := testGate()
	record := journal.Open("")
	table := terminal.NewTable(TerminalOwner(gate), ClosedFunc(record))
	mux := http.NewServeMux()
	RegisterTerminal(mux, &Terminal{Gate: gate, Table: table, Record: record})
	server := httptest.NewServer(Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	res, err := http.Post(server.URL+"/api/v1/login", "", strings.NewReader(signIn))
	if err != nil || res.StatusCode != 200 {
		t.Fatal("login", err)
	}
	cookie := res.Cookies()[0]
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	open := func() *websocket.Conn {
		t.Helper()
		id, err := table.Add(cookie.Value, "127.0.0.1", "deaf", deafShell{make(chan struct{})})
		if err != nil {
			t.Fatal(err)
		}
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/api/v1/terminal/sessions/"+id+"/io",
			&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {cookie.String()}}})
		if err != nil {
			t.Fatal(err)
		}
		return conn
	}
	ended := func(reason string) (n int) {
		for _, e := range record.Recent("", 50) {
			if e.Action == "close" && e.Result == reason {
				n++
			}
		}
		return n
	}
	waitFor := func(reason string, n int) {
		t.Helper()
		for start := time.Now(); ended(reason) < n; time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > 3*time.Second {
				t.Fatalf("%d of %d terminals ended as %s", ended(reason), n, reason)
			}
		}
	}
	for range terminal.MaxPerOwner {
		conn := open()
		for range 3 {
			conn.Write(ctx, websocket.MessageBinary, make([]byte, 30<<10))
		}
		conn.CloseNow()
	}
	waitFor("disconnected", terminal.MaxPerOwner)

	// A browser that stays but fills the queue is told why its terminal ended.
	defer func(d time.Duration) { inputWait = d }(inputWait)
	inputWait = 200 * time.Millisecond
	conn := open()
	go func() {
		for conn.Write(ctx, websocket.MessageBinary, make([]byte, 60<<10)) == nil {
		}
	}()
	_, _, err = conn.Read(ctx)
	var closed websocket.CloseError
	if !errors.As(err, &closed) || closed.Reason != "inputFull" {
		t.Fatal("the browser does not learn the reason:", err)
	}
	waitFor("inputFull", 1)
}
