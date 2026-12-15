package httpapi

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"owohost/internal/auth"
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
	encoded, _ := auth.Hash("long enough password")
	gate, _ := auth.NewGate(encoded)
	record := journal.Open("")
	restarts := make(chan struct{}, 4)
	self, _ := os.Executable()
	out := filepath.Join(data, "fake-account")
	system := &System{
		Gate: gate, Record: record, Choices: netcfg.Open(data), Listen: "127.0.0.1", Address: "127.0.0.1", Port: 47999,
		Restart: func() { restarts <- struct{}{} },
		VMRest:  client, Account: vmrestaccount.Open(data), Program: self, ProgramEnv: append(os.Environ(), "FAKE_VMREST_OUT="+out),
	}
	mux := http.NewServeMux()
	RegisterSettings(mux, gate, false, func(string) error { return nil }, record)
	RegisterSystem(mux, system)
	server := httptest.NewServer(Secure(mux, gate, []string{"127.0.0.1"}, record))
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
	expect(200, "authenticated", "POST", "/api/v1/login", `{"password":"long enough password"}`)
	expect(403, "elevationRequired", "POST", "/api/v1/settings/vmrest", create)
	expect(403, "elevationRequired", "POST", "/api/v1/settings/listen", `{"address":"127.0.0.1"}`)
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
	if status, body := call("GET", "/api/v1/settings/vmrest", ""); status != 200 || strings.Contains(body, "Probe-pw1x") {
		t.Fatal("the password must never be sent back", body)
	}

	// Addresses outside this host's private ones are refused, and nothing restarts.
	for _, bad := range []string{`{"address":"0.0.0.0"}`, `{"address":"8.8.8.8"}`, `{"address":"10.255.255.254"}`} {
		expect(400, "invalid", "POST", "/api/v1/settings/listen", bad)
	}
	expect(409, "unchanged", "POST", "/api/v1/settings/listen", `{"address":"127.0.0.1"}`)
	if len(restarts) != 0 {
		t.Fatal("a refused change restarted the panel")
	}
	for _, e := range record.Recent("", 50) {
		if strings.Contains(e.Detail, "Probe-pw1x") {
			t.Fatal("no password in the journal")
		}
	}
}
