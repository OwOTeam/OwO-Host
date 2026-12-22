package httpapi

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"owohost/internal/access"
	"owohost/internal/auth"
	"owohost/internal/entry"
	"owohost/internal/hostadmin"
	"owohost/internal/journal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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
	RegisterAdmin(mux, NewAdmin(gate, noGroups(), record, hostadmin.NewClient(socket)))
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

// bob may manage host access but is no super user. He cannot hand out rights in the panel by
// putting an account into a group, or making one, that access.json names.
func TestOnlySuperUsersPutAccountsIntoPermissionGroups(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the helper listens on a Unix socket")
	}
	socket := filepath.Join(t.TempDir(), "agent.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	var reached atomic.Int32
	helper := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		w.Write([]byte(`{}`))
	})}
	go helper.Serve(ln)
	defer helper.Close()

	policy, _ := access.Open("")
	manage := map[access.Section]access.Level{access.Host: access.Manage}
	if _, err := policy.Save(access.Policy{Groups: []access.Group{
		{Name: "hosts", Permissions: manage, Users: []string{"bob", "gone"}},
		{Name: "system", Permissions: map[access.Section]access.Level{access.System: access.Manage}, SystemGroups: []string{"ops"}},
	}}); err != nil {
		t.Fatal(err)
	}
	gate := auth.NewGate(testAccounts{}, func(a auth.Account) bool { return policy.Get().MaySignIn(a) })
	record := journal.Open("")
	mux := http.NewServeMux()
	RegisterAdmin(mux, NewAdmin(gate, policy, record, hostadmin.NewClient(socket)))
	server := httptest.NewServer(Secure(mux, gate, policy, entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	client := func(user string) func(path, body string) (int, string) {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar}
		post := func(path, body string) (int, string) {
			t.Helper()
			res, err := c.Post(server.URL+path, "application/json", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			data, _ := io.ReadAll(res.Body)
			return res.StatusCode, string(data)
		}
		post("/api/v1/login", `{"user":"`+user+`","password":"`+testPassword+`"}`)
		if code, body := post("/api/v1/elevate", `{"password":"`+testPassword+`"}`); code != 200 {
			t.Fatalf("%d %s", code, body)
		}
		return post
	}
	const accounts = "/api/v1/admin/accounts"
	refused := [][2]string{
		{accounts + "/groups/ops/members", `{"user":"bob","member":true}`},
		{accounts + "/groups/%6fps/members", `{"user":"bob","Member":false,"member":true}`},
		{accounts + "/users", `{"name":"eve","groups":["dev","ops"]}`},
		{accounts + "/users", `{"name":"ops"}`},  // useradd makes a group of the same name
		{accounts + "/users", `{"name":"gone"}`}, // a deleted user's rights are still there
	}
	bob, alice := client("bob"), client("alice")
	for _, c := range refused {
		if code, body := bob(c[0], c[1]); code != 403 || !strings.Contains(body, "superOnly") {
			t.Errorf("%v: %d %s", c, code, body)
		}
	}
	if code, body := bob(accounts+"/groups/ops/members", `{"user":"bob","member":true} {}`); code != 400 {
		t.Errorf("%d %s", code, body)
	}
	if reached.Load() != 0 {
		t.Fatal("the helper was reached")
	}
	if entries, _ := json.Marshal(record.Recent("", 9)); !strings.Contains(string(entries), `"action":"groupMember","detail":"ops bob","result":"superOnly"`) {
		t.Errorf("%s", entries)
	}
	for _, c := range [][2]string{
		{accounts + "/groups/ops/members", `{"user":"bob","member":false}`}, // taking rights away is fine
		{accounts + "/groups/dev/members", `{"user":"bob","member":true}`},
		{accounts + "/users", `{"name":"eve","groups":["dev"]}`},
		{accounts + "/groups", `{"name":"ops"}`},
	} {
		if code, body := bob(c[0], c[1]); code != 200 {
			t.Errorf("%v: %d %s", c, code, body)
		}
	}
	for _, c := range refused {
		if code, body := alice(c[0], c[1]); code != 200 {
			t.Errorf("a super user, %v: %d %s", c, code, body)
		}
	}
}

// Setting someone's password lets one sign in as them, so an account that holds rights in the panel
// is a super user's to change. One's own password and accounts without rights stay open.
func TestAdminPasswordOfAccountWithRights(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the helper's socket is a Unix one here")
	}
	socket := filepath.Join(t.TempDir(), "agent.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	var changed []string
	helper := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Write([]byte(`{"users":[{"name":"bob","groups":["bob"]},{"name":"carol","groups":["carol","ops"]},{"name":"dave","groups":["dave"]}]}`))
			return
		}
		changed = append(changed, r.URL.Path)
		w.Write([]byte(`{}`))
	})}
	go helper.Serve(ln)
	defer helper.Close()
	policy, _ := access.Open("")
	if _, err := policy.Save(access.Policy{Groups: []access.Group{
		{Name: "hosts", Permissions: map[access.Section]access.Level{access.Host: access.Manage}, Users: []string{"bob"}},
		{Name: "system", Permissions: map[access.Section]access.Level{access.System: access.Manage}, SystemGroups: []string{"ops"}},
	}}); err != nil {
		t.Fatal(err)
	}
	gate := auth.NewGate(testAccounts{}, func(a auth.Account) bool { return policy.Get().MaySignIn(a) })
	mux := http.NewServeMux()
	RegisterAdmin(mux, NewAdmin(gate, policy, journal.Open(""), hostadmin.NewClient(socket)))
	server := httptest.NewServer(Secure(mux, gate, policy, entry.Off(), []string{"127.0.0.1"}, journal.Open("")))
	defer server.Close()
	set := func(as, name string) int {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar}
		var code int
		for _, step := range [][3]string{
			{"POST", "/api/v1/login", `{"user":"` + as + `","password":"` + testPassword + `"}`},
			{"POST", "/api/v1/elevate", `{"password":"` + testPassword + `"}`},
			{"PUT", "/api/v1/admin/accounts/users/" + name + "/password", `{"password":"another long one"}`},
		} {
			req, _ := http.NewRequest(step[0], server.URL+step[1], strings.NewReader(step[2]))
			res, err := c.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			code = res.StatusCode
		}
		return code
	}
	if code := set("bob", "carol"); code != 403 || len(changed) != 0 {
		t.Fatalf("%d %v", code, changed)
	}
	for _, c := range [][2]string{{"bob", "dave"}, {"bob", "bob"}, {"alice", "carol"}} {
		if code := set(c[0], c[1]); code != 200 {
			t.Errorf("%v: %d", c, code)
		}
	}
}
