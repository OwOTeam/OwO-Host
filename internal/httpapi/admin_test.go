package httpapi

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"owohost/internal/entry"
	"owohost/internal/hostadmin"
	"owohost/internal/journal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The host access pages reach the root helper only after login, and every change needs the
// password again; the journal names what changed but never holds the password sent along.
func TestAdminForwardsChangesOnlyAfterTheSecondPassword(t *testing.T) {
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
	seen := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
	helper := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
		mu.Unlock()
		if r.URL.Path == "/v1/accounts/users/root" {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"error":"protected"}`))
			return
		}
		w.Write([]byte(`{"name":"bob"}`))
	})}
	go helper.Serve(ln)
	defer helper.Close()

	gate := testGate()
	record := journal.Open("")
	mux := http.NewServeMux()
	RegisterSettings(mux, false)
	RegisterAdmin(mux, NewAdmin(gate, record, hostadmin.NewClient(socket)))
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

	if status, _ := call("GET", "/api/v1/admin/accounts", ""); status != 401 {
		t.Fatalf("signed out: %d", status)
	}
	call("POST", "/api/v1/login", signIn)
	if _, body := call("GET", "/api/v1/admin", ""); body["running"] != true {
		t.Fatalf("%v", body)
	}
	if status, _ := call("GET", "/api/v1/admin/accounts", ""); status != 200 {
		t.Fatal(status)
	}
	create := `{"name":"bob","password":"secret password 1"}`
	if status, body := call("POST", "/api/v1/admin/accounts/users", create); status != 403 || body["error"] != "elevationRequired" {
		t.Fatalf("%d %v", status, body)
	}
	// A client tunnel's file holds its private key: it goes to the helper, never into the journal.
	tunnel := `{"name":"home","config":"[Interface]\nPrivateKey = c2VjcmV0IGtleSBzZWNyZXQga2V5IHNlY3JldCBrZXk=\n"}`
	if status, body := call("POST", "/api/v1/admin/wireguard/clients/import", tunnel); status != 403 || body["error"] != "elevationRequired" {
		t.Fatalf("%d %v", status, body)
	}
	if status, body := call("PUT", "/api/v1/admin/dns", `{"enabled":false}`); status != 403 || body["error"] != "elevationRequired" {
		t.Fatalf("%d %v", status, body)
	}
	if slices.ContainsFunc(seen(), func(c string) bool { return strings.HasPrefix(c, "POST") || strings.HasPrefix(c, "PUT") }) {
		t.Fatalf("the change must not reach the helper: %v", seen())
	}
	call("POST", "/api/v1/elevate", `{"password":"long enough password"}`)
	if status, body := call("POST", "/api/v1/admin/accounts/users", create); status != 200 || body["name"] != "bob" {
		t.Fatalf("%d %v", status, body)
	}
	if !slices.Contains(seen(), "POST /v1/accounts/users "+create) {
		t.Fatalf("%v", seen())
	}
	if status, _ := call("POST", "/api/v1/admin/wireguard/clients/import", tunnel); status != 200 || !slices.Contains(seen(), "POST /v1/wireguard/clients/import "+tunnel) {
		t.Fatalf("%d %v", status, seen())
	}
	if status, body := call("DELETE", "/api/v1/admin/accounts/users/root", `{}`); status != 403 || body["error"] != "protected" {
		t.Fatalf("the helper's answer passes through: %d %v", status, body)
	}
	// The journal names the DNS records, also those of an import, and a new name once.
	call("POST", "/api/v1/admin/dns/records", `{"records":[{"name":"git","address":"192.168.0.21"},{"name":"nas","address":"192.168.0.20"}]}`)
	call("PUT", "/api/v1/admin/dns/records/git.home.arpa", `{"name":"git.home.arpa","address":"192.168.0.22"}`)
	call("PUT", "/api/v1/admin/dns/groups/Web%2FAPI", `{"name":"Services","names":["git.home.arpa"]}`)
	names, _ := json.Marshal(record.Recent("", 3))
	if !strings.Contains(string(names), `"action":"dnsGroupChange","detail":"Web/API Services","result":"ok"`) || !strings.Contains(string(names), `"action":"dnsRecordAdd","detail":"git nas","result":"ok"`) || !strings.Contains(string(names), `"action":"dnsRecordChange","detail":"git.home.arpa","result":"ok"`) {
		t.Fatalf("%s", names)
	}
	entries, _ := json.Marshal(record.Recent("", 10))
	text := string(entries)
	if !strings.Contains(text, `"action":"userCreate","detail":"bob","result":"ok"`) || !strings.Contains(text, `"action":"userDelete","detail":"root","result":"protected"`) {
		t.Fatalf("%s", text)
	}
	if strings.Contains(text, "secret password") || strings.Contains(text, "PrivateKey") || !strings.Contains(text, `"action":"wgClientImport","detail":"home","result":"ok"`) {
		t.Fatalf("no password or key in the journal: %s", text)
	}

	helper.Close()
	os.Remove(socket)
	if status, body := call("GET", "/api/v1/admin/wireguard", ""); status != 503 || body["error"] != "agentOff" {
		t.Fatalf("%d %v", status, body)
	}
	if _, body := call("GET", "/api/v1/admin", ""); body["running"] != false {
		t.Fatalf("%v", body)
	}
}
