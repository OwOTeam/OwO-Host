package httpapi

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"owohost/internal/entry"
	"owohost/internal/guide"
	"owohost/internal/hostadmin"
	"owohost/internal/journal"
)

// The panel says what is installed so the navigation can hide what cannot work. VMware is never
// offered for installing; the helper's components install only after the second password, from
// this site, and are journaled.
func TestComponentsSayWhatIsMissing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the helper listens on a Unix socket")
	}
	socket := filepath.Join(t.TempDir(), "agent.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	var installs []string
	helper := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/components":
			w.Write([]byte(`{"apt":true,"components":[{"id":"wireguard","installed":false,"packages":["wireguard-tools","iptables","qrencode"]},{"id":"nftables","installed":true,"packages":["nftables"]}]}`))
		case "POST /v1/components/wireguard/install":
			installs = append(installs, r.URL.Path)
			w.Write([]byte(`{"result":"ok"}`))
		default:
			http.NotFound(w, r)
		}
	})}
	go helper.Serve(ln)
	defer helper.Close()

	gate, record := testGate(), journal.Open("")
	mux := http.NewServeMux()
	admin := NewAdmin(gate, noGroups(), record, hostadmin.NewClient(socket))
	RegisterAdmin(mux, admin)
	vmware := false
	guides, _ := guide.Open(t.TempDir(), nil)
	yes := true
	guides.Change("alice", guide.Change{IgnoreVMware: &yes})
	RegisterComponents(mux, admin, func() bool { return vmware }, guides)
	server := httptest.NewServer(Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	origin := ""
	send := func(method, path, body string) (int, string) {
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
		return res.StatusCode, string(data)
	}
	list := func() map[string]component {
		t.Helper()
		status, body := send("GET", "/api/v1/components", "")
		var answer struct {
			SchemaVersion int
			Components    []component
		}
		if status != 200 || json.Unmarshal([]byte(body), &answer) != nil || answer.SchemaVersion != 1 {
			t.Fatalf("%d %s", status, body)
		}
		found := map[string]component{}
		for _, c := range answer.Components {
			found[c.ID] = c
		}
		return found
	}

	if status, _ := send("GET", "/api/v1/components", ""); status != 401 {
		t.Fatalf("signed out: %d", status)
	}
	if status, body := send("POST", "/api/v1/login", signIn); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	got := list()
	if c := got["vmware"]; c.Installed || c.CanInstall {
		t.Fatalf("VMware is missing and never installed by the panel: %+v", c)
	}
	if c := got["wireguard"]; c.Installed || !c.CanInstall || len(c.Packages) != 3 {
		t.Fatalf("%+v", c)
	}
	if c := got["nftables"]; !c.Installed || c.CanInstall {
		t.Fatalf("an installed component offers no install: %+v", c)
	}
	if !guides.Get("alice").IgnoreVMware {
		t.Fatal("the ignored reminder came back while VMware is still missing")
	}
	vmware = true
	if !list()["vmware"].Installed {
		t.Fatal("Workstation installed later shows without a restart")
	}
	if guides.Get("alice").IgnoreVMware {
		t.Fatal("once installed, a later removal is reported again")
	}

	if status, body := send("POST", "/api/v1/admin/components/wireguard/install", ""); status != 403 || !strings.Contains(body, "elevationRequired") {
		t.Fatalf("%d %s", status, body)
	}
	if status, _ := send("POST", "/api/v1/elevate", `{"password":"long enough password"}`); status != 200 {
		t.Fatal("elevate")
	}
	origin = "http://evil.example"
	if status, _ := send("POST", "/api/v1/admin/components/wireguard/install", ""); status != 403 {
		t.Fatalf("cross-site: %d", status)
	}
	origin = ""
	if status, body := send("POST", "/api/v1/admin/components/wireguard/install", ""); status != 200 || len(installs) != 1 {
		t.Fatalf("%d %s %v", status, body, installs)
	}
	journaled := false
	for _, e := range record.Recent("", 20) {
		journaled = journaled || (e.Action == "componentInstall" && e.Detail == "wireguard" && e.Result == "ok")
	}
	if !journaled {
		t.Fatalf("%+v", record.Recent("", 20))
	}
}
