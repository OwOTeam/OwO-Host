package httpapi

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"owohost/internal/entry"
	"owohost/internal/journal"
)

func TestThePanelHidesBehindItsEntry(t *testing.T) {
	door, err := entry.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first := door.Path()
	gate := testGate()
	record := journal.Open("")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "panel") })
	RegisterEntry(mux, gate, door, record)
	RegisterOperations(mux, record)
	server := httptest.NewServer(Secure(mux, gate, noGroups(), door, []string{"127.0.0.1"}, record))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	call := func(c *http.Client, method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(data)
	}
	// A stranger sees a plain 404 everywhere, the API and the login included.
	for _, path := range []string{"/", "/vms", "/api/v1/session", "/assets/index.js", "/" + first + "x"} {
		if code, body := call(browser, "GET", path, ""); code != 404 || body != "404 page not found\n" {
			t.Fatalf("%s: %d %q", path, code, body)
		}
	}
	if code, _ := call(browser, "POST", "/api/v1/login", signIn); code != 404 {
		t.Fatalf("login without the entry: %d", code)
	}
	// The entry leads to the panel and remembers the browser.
	if code, body := call(browser, "GET", "/"+first, ""); code != 200 || body != "panel" {
		t.Fatalf("entry: %d %q", code, body)
	}
	if code, _ := call(browser, "GET", "/api/v1/session", ""); code != 200 {
		t.Fatalf("after the entry: %d", code)
	}
	call(browser, "POST", "/api/v1/login", signIn)
	// Changing it asks for the password again, signs everyone out and retires the old cookie.
	if code, body := call(browser, "PUT", "/api/v1/settings/entry", `{"path":"new-door-2026"}`); code != 403 || !strings.Contains(body, "elevationRequired") {
		t.Fatalf("%d %s", code, body)
	}
	call(browser, "POST", "/api/v1/elevate", `{"password":"`+testPassword+`"}`)
	if code, body := call(browser, "PUT", "/api/v1/settings/entry", `{"path":"assets"}`); code != 400 || !strings.Contains(body, "entryTaken") {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := call(browser, "PUT", "/api/v1/settings/entry", `{"path":"new-door-2026"}`); code != 200 {
		t.Fatal(code)
	}
	if code, _ := call(browser, "GET", "/api/v1/session", ""); code != 404 {
		t.Fatalf("the old entry still works: %d", code)
	}
	call(browser, "GET", "/new-door-2026", "")
	if code, body := call(browser, "GET", "/api/v1/session", ""); code != 200 || !strings.Contains(body, `"authenticated":false`) {
		t.Fatalf("everyone signs in again: %d %s", code, body)
	}
	for _, e := range record.Recent("", 20) {
		if strings.Contains(e.Detail+e.VM, "new-door") || strings.Contains(e.Detail+e.VM, first) {
			t.Fatalf("the entry is in the journal: %+v", e)
		}
	}
}
