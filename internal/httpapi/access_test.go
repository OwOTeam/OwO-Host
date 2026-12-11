package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"owovm/internal/auth"
	"owovm/internal/inventory"
	"owovm/internal/power"
	"strings"
	"testing"
)

type stub struct{ applied []string }

func (s *stub) Read(context.Context) ([]inventory.Machine, string) {
	return []inventory.Machine{{ID: "1", Name: "prod", Power: "poweredOn"}}, "connected"
}
func (s *stub) PowerState(context.Context, string) (string, string) { return "poweredOn", "" }
func (s *stub) Power(_ context.Context, _ inventory.Machine, action string) string {
	s.applied = append(s.applied, action)
	return ""
}

func TestLoginProtectsReadsAndWrites(t *testing.T) {
	encoded, err := auth.Hash("long enough password")
	if err != nil {
		t.Fatal(err)
	}
	gate, err := auth.NewGate(encoded)
	if err != nil {
		t.Fatal(err)
	}
	machine := &stub{}
	monitor := inventory.New("mock", machine)
	monitor.Refresh(context.Background())
	operations := power.New(machine, []string{"prod"})
	mux := http.NewServeMux()
	Register(mux, monitor, operations)
	RegisterPower(mux, monitor, operations)
	server := httptest.NewServer(Secure(mux, gate, []string{"127.0.0.1"}))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	call := func(method, path, body string, header ...string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		for i := 0; i < len(header); i += 2 {
			if header[i] == "Host" {
				req.Host = header[i+1]
			}
			req.Header.Set(header[i], header[i+1])
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(data)
	}
	expect := func(status int, contains, method, path, body string, header ...string) {
		t.Helper()
		got, data := call(method, path, body, header...)
		if got != status || !strings.Contains(data, contains) {
			t.Fatalf("%s %s: %d %s", method, path, got, data)
		}
	}
	const powerPath = "/api/v1/vms/1/power"
	shutdown := `{"action":"shutdown","confirm":"prod"}`

	expect(401, "loginRequired", "GET", "/api/v1/inventory", "")
	expect(401, "loginRequired", "POST", powerPath, shutdown)
	expect(401, "wrongPassword", "POST", "/api/v1/login", `{"password":"guess"}`)
	expect(200, `"authenticated":true`, "POST", "/api/v1/login", `{"password":"long enough password"}`)
	expect(200, `"protected":true`, "GET", "/api/v1/inventory", "")
	expect(421, "", "GET", "/api/v1/inventory", "", "Host", "attacker.example")
	expect(403, "", "POST", powerPath, shutdown, "Sec-Fetch-Site", "cross-site")
	expect(403, "", "POST", powerPath, shutdown, "Origin", "https://attacker.example")
	expect(400, "confirmRequired", "POST", powerPath, `{"action":"shutdown"}`)
	expect(404, "notFound", "POST", "/api/v1/vms/2/power", shutdown)
	if len(machine.applied) != 0 {
		t.Fatal("a refused request reached the machine", machine.applied)
	}
	expect(200, "ok", "POST", powerPath, shutdown)
	expect(200, "", "POST", "/api/v1/logout", "")
	expect(401, "loginRequired", "GET", "/api/v1/inventory", "")
	if len(machine.applied) != 1 || machine.applied[0] != "shutdown" {
		t.Fatal(machine.applied)
	}
}
