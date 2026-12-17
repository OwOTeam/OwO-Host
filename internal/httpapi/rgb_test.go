package httpapi

import (
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"owohost/internal/entry"
	"owohost/internal/journal"
	"owohost/internal/openrgb"
	"owohost/internal/rgb"
)

// Lighting changes need a login from this site and the password again, and leave a journal line.
func TestRGBIsGuarded(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go openrgb.NewFake().Serve(l)
	lights, _ := rgb.Open(l.Addr().String(), t.TempDir())
	gate, record := testGate(), journal.Open("")
	mux := http.NewServeMux()
	RegisterRGB(mux, gate, lights, record)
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
	off := `{"action":"off"}`
	expect(401, "loginRequired", "GET", "/api/v1/rgb", "")
	expect(401, "loginRequired", "PUT", "/api/v1/rgb/0", off)
	expect(401, "loginRequired", "PUT", "/api/v1/rgb/alert", `{"enabled":true,"color":"#ff0000","level":"critical"}`)
	expect(200, "", "POST", "/api/v1/login", signIn)
	expect(200, `"available":true`, "GET", "/api/v1/rgb", "")
	expect(403, "elevationRequired", "PUT", "/api/v1/rgb/0", off)
	expect(200, "", "POST", "/api/v1/elevate", `{"password":"long enough password"}`)
	origin = "http://evil.example"
	expect(403, "", "PUT", "/api/v1/rgb/0", off)
	origin = ""
	expect(200, "ok", "PUT", "/api/v1/rgb/0", off)
	expect(400, "invalid", "PUT", "/api/v1/rgb/0", `{"action":"color","color":"red"}`)
	expect(404, "notFound", "PUT", "/api/v1/rgb/7", off)
	expect(200, `"saved":{"action":"off"}`, "GET", "/api/v1/rgb", "")
	expect(400, "invalid", "PUT", "/api/v1/rgb/alert", `{"enabled":true,"color":"#ff0000","level":"info"}`)
	expect(200, `"showing":false`, "PUT", "/api/v1/rgb/alert", `{"enabled":true,"color":"#ff0000","level":"critical"}`)
	expect(200, `"alert":{"enabled":true`, "GET", "/api/v1/rgb", "")
	if e := record.Recent("", 5)[1:]; len(e) == 0 || e[0].Kind != "rgb" || e[0].VM != "Corsair Vengeance RGB Pro DDR4" || e[0].Result != "ok" || e[0].Detail != "off" {
		t.Fatalf("journal: %+v", e)
	}
}
