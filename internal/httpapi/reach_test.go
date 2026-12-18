package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"owohost/internal/ddns"
	"owohost/internal/entry"
	"owohost/internal/forward"
	"owohost/internal/journal"
	"strconv"
	"strings"
	"testing"
)

type oneZone struct{ records []ddns.Record }

func (z *oneZone) Zones(context.Context, string) ([]ddns.Zone, error) {
	return []ddns.Zone{{ID: "z1", Name: "example.com"}}, nil
}
func (z *oneZone) List(context.Context, string, string) ([]ddns.Record, error) {
	return z.records, nil
}
func (z *oneZone) Find(context.Context, string, string, string, string) ([]ddns.Record, error) {
	return z.records, nil
}
func (z *oneZone) Create(_ context.Context, _, _ string, r ddns.Record) error {
	z.records = append(z.records, r)
	return nil
}
func (z *oneZone) Update(_ context.Context, _, _ string, r ddns.Record, _ *bool) error {
	z.records = []ddns.Record{r}
	return nil
}

// Forwards and DNS records reach beyond the host: every change needs a login from this site and the
// password again, and leaves a line in the journal.
func TestForwardsAndDDNSAreGuarded(t *testing.T) {
	const secret = "cf-token-0123456789abcdef"
	gate := testGate()
	record := journal.Open("")
	forwards, err := forward.Open(forward.Options{Dir: t.TempDir(), Target: func(netip.Addr) string { return "" }})
	if err != nil {
		t.Fatal(err)
	}
	defer forwards.Close()
	provider := &oneZone{records: []ddns.Record{{ID: "r1", Type: "A", Name: "www.example.com", Content: "198.51.100.1"}}}
	dns, err := ddns.Open(ddns.Options{Dir: t.TempDir(), Provider: provider, Report: DDNSReport(record),
		PublicIP: func(context.Context, bool) (netip.Addr, error) { return netip.MustParseAddr("203.0.113.7"), nil }})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterSettings(mux, false)
	RegisterForwards(mux, gate, forwards, record)
	RegisterDDNS(mux, gate, dns, record)
	server := httptest.NewServer(Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	origin := ""
	expect := func(status int, contains, method, path, body string) string {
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
		if strings.Contains(string(data), secret) {
			t.Fatalf("%s %s shows the token", method, path)
		}
		return string(data)
	}

	target, _ := net.Listen("tcp4", "127.0.0.1:0")
	defer target.Close()
	free, _ := net.Listen("tcp4", "127.0.0.1:0")
	port := free.Addr().(*net.TCPAddr).Port
	free.Close()
	rule := `{"name":"web","protocol":"tcp","listenIp":"127.0.0.1","listenPort":` + strconv.Itoa(port) + `,"targetIp":"127.0.0.1","targetPort":` + strconv.Itoa(target.Addr().(*net.TCPAddr).Port) + `}`
	changes := [][3]string{
		{"POST", "/api/v1/forwards/check", rule}, {"POST", "/api/v1/forwards", rule},
		{"PUT", "/api/v1/forwards/x", `{"enabled":true}`}, {"DELETE", "/api/v1/forwards/x", ""},
		{"PUT", "/api/v1/ddns/token", `{"token":"` + secret + `"}`}, {"DELETE", "/api/v1/ddns/token", ""},
		{"PUT", "/api/v1/ddns/interval", `{"minutes":10}`}, {"POST", "/api/v1/ddns/records", `{}`},
		{"PUT", "/api/v1/ddns/records/x", `{"enabled":true}`}, {"DELETE", "/api/v1/ddns/records/x", ""},
	}
	for _, c := range changes {
		expect(401, "loginRequired", c[0], c[1], c[2])
	}
	expect(401, "loginRequired", "GET", "/api/v1/forwards", "")
	expect(401, "loginRequired", "GET", "/api/v1/ddns", "")
	expect(200, "", "POST", "/api/v1/login", signIn)
	for _, c := range changes {
		expect(403, "elevationRequired", c[0], c[1], c[2])
	}
	expect(200, "", "POST", "/api/v1/elevate", `{"password":"long enough password"}`)
	origin = "http://evil.example"
	for _, c := range changes {
		expect(403, "", c[0], c[1], c[2])
	}
	origin = ""
	if len(forwards.List()) != 0 || dns.View().TokenSet {
		t.Fatal("nothing may have changed yet")
	}

	expect(200, `"listen":"","target":""`, "POST", "/api/v1/forwards/check", rule)
	var added forward.Rule
	json.Unmarshal([]byte(expect(200, `"id":`, "POST", "/api/v1/forwards", rule)), &added)
	expect(409, "duplicate", "POST", "/api/v1/forwards", rule)
	expect(400, "targetAddress", "POST", "/api/v1/forwards", strings.Replace(rule, `"targetIp":"127.0.0.1"`, `"targetIp":"nas"`, 1))
	expect(200, `"listeningSince":"`, "GET", "/api/v1/forwards", "")
	expect(200, `"target":""`, "POST", "/api/v1/forwards/"+added.ID+"/probe", "")
	expect(404, "notFound", "POST", "/api/v1/forwards/none/probe", "")
	expect(400, "invalid", "PUT", "/api/v1/forwards/"+added.ID, `{}`)
	expect(200, `"enabled":false`, "PUT", "/api/v1/forwards/"+added.ID, `{"enabled":false}`)
	expect(200, "", "DELETE", "/api/v1/forwards/"+added.ID, "")

	expect(409, "noToken", "GET", "/api/v1/ddns/zones", "")
	expect(409, "noToken", "GET", "/api/v1/ddns/zones/z1/records", "")
	expect(400, "tokenFormat", "PUT", "/api/v1/ddns/token", `{"token":"no"}`)
	expect(200, `"tokenSet":true`, "PUT", "/api/v1/ddns/token", `{"token":"`+secret+`"}`)
	expect(200, "example.com", "GET", "/api/v1/ddns/zones", "")
	expect(200, `"name":"www.example.com"`, "GET", "/api/v1/ddns/zones/z1/records", "")
	expect(409, `"detail":"198.51.100.1"`, "POST", "/api/v1/ddns/records", `{"zoneId":"z1","name":"www","type":"A"}`)
	expect(200, `"ip":"203.0.113.7"`, "POST", "/api/v1/ddns/records", `{"zoneId":"z1","name":"www","type":"A","overwrite":true}`)
	expect(400, "invalid", "PUT", "/api/v1/ddns/interval", `{"minutes":0}`)
	provider.records[0].Content = "198.51.100.9"
	expect(200, `"code":""`, "POST", "/api/v1/ddns/check", "")

	var lines []string
	for _, e := range record.Recent("", 50) {
		if e.Kind == "forward" || e.Kind == "ddns" {
			lines = append(lines, e.Action+" "+e.Result)
		}
		if strings.Contains(e.VM+e.Detail, secret) {
			t.Fatal("the journal must not hold the token")
		}
	}
	want := "update ok, interval invalid, add ok, add recordExists, token ok, token tokenFormat, delete ok, disable ok, add duplicate, add ok"
	if got := strings.Join(lines, ", "); got != want {
		t.Fatalf("journal: %s", got)
	}
}
