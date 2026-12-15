package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"owohost/internal/auth"
	"owohost/internal/connections"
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
	encoded, _ := auth.Hash("long enough password")
	gate, _ := auth.NewGate(encoded)
	record := journal.Open("")
	data := t.TempDir()
	table := terminal.NewTable(gate.Valid, ClosedFunc(record))
	mux := http.NewServeMux()
	RegisterSettings(mux, gate, true, func(string) error { return nil }, record)
	RegisterTerminal(mux, &Terminal{
		Gate: gate, Table: table, Record: record,
		Connections: connections.Open(data), Keys: sshkeys.OpenStore(data),
		KnownHosts: filepath.Join(data, "known_hosts"), Authorized: filepath.Join(data, "authorized_keys"),
	})
	server := httptest.NewServer(Secure(mux, gate, []string{"127.0.0.1"}, record))
	defer server.Close()

	login := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar}
		res, err := c.Post(server.URL+"/api/v1/login", "", strings.NewReader(`{"password":"long enough password"}`))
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
