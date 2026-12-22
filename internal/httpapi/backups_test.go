package httpapi

import (
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"owohost/internal/entry"
	"owohost/internal/hostadmin"
	"owohost/internal/journal"
)

// Deleting a backup asks for the password with every delete: the five-minute grace of other host
// changes does not count, a wrong password reaches nothing, and the journal never holds it.
func TestBackupDeleteAsksForThePasswordEveryTime(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the helper listens on a Unix socket")
	}
	socket := filepath.Join(t.TempDir(), "agent.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []string
	helper := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.EscapedPath())
		mu.Unlock()
		w.Write([]byte(`{"deleted":{}}`))
	})}
	go helper.Serve(ln)
	defer helper.Close()
	seen := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}

	gate, record := testGate(), journal.Open("")
	mux := http.NewServeMux()
	admin := NewAdmin(gate, noGroups(), record, hostadmin.NewClient(socket))
	RegisterAdmin(mux, admin)
	RegisterBackups(mux, admin)
	server := httptest.NewServer(Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	origin := ""
	expect := func(status int, contains, method, path, body string) {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		if res.StatusCode != status || !strings.Contains(string(data), contains) {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, data)
		}
	}
	const pw = "long enough password"
	del := func(id, password string) string { return `{"id":"` + id + `","password":"` + password + `"}` }

	expect(401, "loginRequired", "POST", "/api/v1/backups/delete", del("deploy/owohost-20261218-0058", pw))
	expect(200, "", "POST", "/api/v1/login", signIn)
	origin = "http://evil.example"
	expect(403, "", "POST", "/api/v1/backups/delete", del("deploy/owohost-20261218-0058", pw))
	origin = ""
	// The five-minute grace that other host changes use does not cover a delete.
	expect(200, "", "POST", "/api/v1/elevate", `{"password":"`+pw+`"}`)
	expect(403, "wrongPassword", "POST", "/api/v1/backups/delete", del("deploy/owohost-20261218-0058", ""))
	expect(403, "wrongPassword", "POST", "/api/v1/backups/delete", del("deploy/owohost-20261218-0058", "guess"))
	expect(400, "invalid", "POST", "/api/v1/backups/delete", del("deploy/../etc", pw))
	expect(400, "invalid", "POST", "/api/v1/backups/delete", del("nothing", pw))
	if len(seen()) != 0 {
		t.Fatalf("the helper was reached: %v", seen())
	}
	expect(200, "deleted", "POST", "/api/v1/backups/delete", del("deploy/owohost-20261218-0058", pw))
	expect(403, "wrongPassword", "POST", "/api/v1/backups/delete", del("upload/eb898d2", "")) // and again for the next
	expect(200, "deleted", "POST", "/api/v1/backups/delete", del("upload/eb898d2", pw))
	if s := seen(); len(s) != 2 || s[0] != "DELETE /v1/backups/deploy/owohost-20261218-0058" || s[1] != "DELETE /v1/backups/upload/eb898d2" {
		t.Fatalf("%v", s)
	}
	var deletes int
	for _, e := range record.Recent("", 50) {
		if strings.Contains(e.Detail+e.Result, pw) {
			t.Fatal("the journal holds the password")
		}
		if e.Action == "backupDelete" && e.Result == "ok" {
			deletes++
		}
	}
	if deletes != 2 {
		t.Fatalf("journaled deletes: %d", deletes)
	}
}
