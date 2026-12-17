package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"owohost/internal/buzzer"
	"owohost/internal/entry"
	"owohost/internal/hostadmin"
	"owohost/internal/journal"
)

// The buzzer's setting and test need a login from this site and the password again.
func TestBuzzerIsGuarded(t *testing.T) {
	var played int
	b, _ := buzzer.Open(t.TempDir(), func(_ context.Context, n []buzzer.Note) error {
		if n[0].Hz == 1 {
			return &hostadmin.Error{Status: http.StatusConflict, Code: "noSpeaker"}
		}
		played++
		return nil
	})
	gate, record := testGate(), journal.Open("")
	mux := http.NewServeMux()
	RegisterBuzzer(mux, gate, b, func(context.Context) (bool, string) { return true, "" }, record)
	server := httptest.NewServer(Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	origin := ""
	expect := func(status int, contains, method, path, body string) {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := browser.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		if res.StatusCode != status || !strings.Contains(string(data), contains) {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, data)
		}
	}
	on := `{"enabled":true,"level":"critical","pattern":"sos"}`
	tune := `{"notes":[{"hz":880,"ms":100}]}`
	expect(401, "loginRequired", "GET", "/api/v1/buzzer", "")
	expect(401, "loginRequired", "PUT", "/api/v1/buzzer", on)
	expect(401, "loginRequired", "POST", "/api/v1/buzzer/test", tune)
	expect(200, "", "POST", "/api/v1/login", signIn)
	expect(200, `"present":true`, "GET", "/api/v1/buzzer", "")
	expect(403, "elevationRequired", "PUT", "/api/v1/buzzer", on)
	expect(403, "elevationRequired", "POST", "/api/v1/buzzer/test", tune)
	expect(200, "", "POST", "/api/v1/elevate", `{"password":"long enough password"}`)
	origin = "http://evil.example"
	expect(403, "", "POST", "/api/v1/buzzer/test", tune)
	origin = ""
	expect(400, "invalid", "PUT", "/api/v1/buzzer", `{"enabled":true,"level":"critical","pattern":"jingle"}`)
	expect(200, `"pattern":"sos"`, "PUT", "/api/v1/buzzer", on)
	expect(200, "ok", "POST", "/api/v1/buzzer/test", tune)
	expect(409, "noSpeaker", "POST", "/api/v1/buzzer/test", `{"notes":[{"hz":1,"ms":100}]}`)
	if played != 1 {
		t.Fatalf("played %d", played)
	}
	if e := record.Recent("", 5); len(e) < 3 || e[0].Kind != "buzzer" || e[0].Result != "noSpeaker" || e[2].Detail != "critical sos" {
		t.Fatalf("journal: %+v", e)
	}
}
