package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"owohost/internal/entry"
	"strings"
	"testing"

	"owohost/internal/access"
	"owohost/internal/auth"
	"owohost/internal/groups"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/notes"
	"owohost/internal/power"
)

// Every route the panel has, with the section and level it asks for. A new route lands in the
// "super only" default until it is added here and to permissions.
func TestEveryRouteAsksForTheRightPermission(t *testing.T) {
	super := need{level: access.Manage + 1}
	for route, want := range map[string]need{
		"GET /api/v1/session":                              anyone,
		"POST /api/v1/login":                               anyone,
		"POST /api/v1/elevate":                             anyone,
		"GET /api/v1/guide":                                anyone,
		"PUT /api/v1/guide":                                anyone,
		"GET /api/v1/overview":                             anyone,
		"PUT /api/v1/overview/layout":                      anyone,
		"PUT /api/v1/overview/devices":                     anyone,
		"PUT /api/v1/overview/look":                        anyone,
		"POST /api/v1/overview/sync":                       super,
		"PUT /api/v1/overview/sync/a1":                     super,
		"DELETE /api/v1/overview/sync/a1":                  super,
		"POST /api/v1/overview/sync/a1":                    super,
		"POST /api/v1/overview/undo":                       super,
		"GET /api/v1/host/events":                          {access.Monitor, access.View},
		"GET /api/v1/devices/usb-changes":                  {access.Monitor, access.View},
		"GET /api/v1/admin/usb":                            {access.Monitor, access.View},
		"POST /api/v1/admin/usb/eject":                     {access.Monitor, access.Operate},
		"POST /api/v1/admin/services/nginx":                {access.Monitor, access.Operate},
		"GET /api/v1/admin/services/nginx/logs":            {access.Monitor, access.View},
		"GET /api/v1/inventory":                            {access.VMs, access.View},
		"GET /api/v1/vms/7/snapshots":                      {access.VMs, access.View},
		"POST /api/v1/vms/7/power":                         {access.VMs, access.Operate},
		"GET /api/v1/vms/7/prompt":                         {access.VMs, access.View},
		"POST /api/v1/vms/7/release":                       {access.VMs, access.Operate},
		"PUT /api/v1/vms/7/note":                           {access.VMs, access.Operate},
		"GET /api/v1/vms/7/console":                        {access.VMs, access.Operate},
		"PUT /api/v1/vms/7/console/size":                   {access.VMs, access.Operate},
		"GET /api/v1/vms/7/console/ws":                     {access.VMs, access.Operate},
		"POST /api/v1/vms/7/snapshots/revert":              {access.VMs, access.Manage},
		"DELETE /api/v1/vms/7":                             {access.VMs, access.Manage},
		"POST /api/v1/vms":                                 {access.VMs, access.Manage},
		"GET /api/v1/images/x.iso/windows":                 {access.VMs, access.Manage},
		"PUT /api/v1/images/x.iso":                         {access.VMs, access.Manage},
		"GET /api/v1/places":                               {access.VMs, access.View},
		"PUT /api/v1/places":                               super,
		"POST /api/v1/vms/register":                        {access.VMs, access.Manage},
		"PUT /api/v1/vms/7/group":                          {access.VMs, access.Operate},
		"POST /api/v1/groups":                              {access.VMs, access.Operate},
		"PUT /api/v1/groups/3":                             {access.VMs, access.Operate},
		"DELETE /api/v1/groups/3":                          {access.VMs, access.Operate},
		"GET /api/v1/admin/firewall":                       {access.Host, access.View},
		"PUT /api/v1/admin/firewall":                       {access.Host, access.Manage},
		"POST /api/v1/admin/accounts/users":                {access.Host, access.Manage},
		"POST /api/v1/forwards":                            {access.Host, access.Manage},
		"PUT /api/v1/ddns/token":                           {access.Host, access.Manage},
		"GET /api/v1/settings/listen":                      {access.System, access.View},
		"POST /api/v1/settings/listen":                     {access.System, access.Manage},
		"POST /api/v1/update/install":                      {access.System, access.Manage},
		"PUT /api/v1/alerts/email":                         {access.System, access.Manage},
		"PUT /api/v1/title":                                {access.System, access.Manage},
		"POST /api/v1/terminal/sessions":                   super,
		"GET /api/v1/terminal/sessions/1/io":               super,
		"GET /api/v1/keys":                                 super,
		"POST /api/v1/connections":                         super,
		"GET /api/v1/access":                               super,
		"PUT /api/v1/access":                               super,
		"GET /api/v1/something/added/later":                super,
		"DELETE /api/v1/networks/vmnet8/forwards/tcp/2222": {access.VMs, access.Manage},
	} {
		method, path, _ := strings.Cut(route, " ")
		if got := needOf(httptest.NewRequest(method, path, nil)); got != want {
			t.Errorf("%s needs %+v, want %+v", route, got, want)
		}
	}
}

// bob is in a group that may look at and switch the virtual machines, nothing more.
func TestAnOrdinaryUserGetsOnlyWhatTheirGroupGrants(t *testing.T) {
	policy, _ := access.Open("")
	policy.Save(access.Policy{Groups: []access.Group{{Name: "虚拟机", Permissions: map[access.Section]access.Level{access.VMs: access.Operate}, Users: []string{"bob"}}}})
	gate := auth.NewGate(testAccounts{}, func(a auth.Account) bool { return policy.Get().MaySignIn(a) })
	machine := &stub{}
	monitor := inventory.New("mock", machine)
	monitor.Refresh(context.Background())
	record := journal.Open("")
	memo, _ := notes.Open("")
	folders, _ := groups.Open(t.TempDir())
	mux := http.NewServeMux()
	operations := power.New(machine, nil)
	Register(mux, monitor, operations, memo, folders)
	RegisterPower(mux, monitor, operations, record)
	RegisterGroups(mux, monitor, folders, record)
	RegisterAccess(mux, gate, policy, nil, record)
	RegisterForwards(mux, gate, nil, record)
	server := httptest.NewServer(Secure(mux, gate, policy, entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	client := func(user string) *http.Client {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar}
		res, err := c.Post(server.URL+"/api/v1/login", "", strings.NewReader(`{"user":"`+user+`","password":"`+testPassword+`"}`))
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("login %s: %v %v", user, err, res.StatusCode)
		}
		return c
	}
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
	bob, alice := client("bob"), client("alice")
	if code, body := call(bob, "GET", "/api/v1/session", ""); code != 200 || !strings.Contains(body, `"vms":"operate"`) || !strings.Contains(body, `"system":"none"`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := call(bob, "GET", "/api/v1/inventory", ""); code != 200 || !strings.Contains(body, `"canOperate":true`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := call(bob, "POST", "/api/v1/vms/1/power", `{"action":"shutdown"}`); code != 200 {
		t.Fatalf("power: %d", code)
	}
	if code, body := call(bob, "POST", "/api/v1/groups", `{"name":"lab"}`); code != 200 {
		t.Fatalf("a category: %d %s", code, body)
	}
	for _, route := range [][2]string{{"DELETE", "/api/v1/vms/1"}, {"GET", "/api/v1/forwards"}, {"GET", "/api/v1/access"}, {"POST", "/api/v1/terminal/sessions"}, {"GET", "/api/v1/host"}} {
		if code, body := call(bob, route[0], route[1], "{}"); code != 403 || !strings.Contains(body, "forbidden") {
			t.Errorf("%v: %d %s", route, code, body)
		}
	}
	// A super user reads the groups; saving asks for the password again, and taking bob out of
	// every group signs him out at once.
	if code, body := call(alice, "GET", "/api/v1/access", ""); code != 200 || !strings.Contains(body, `"name":"虚拟机"`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := call(alice, "PUT", "/api/v1/access", `{"groups":[]}`); code != 403 || !strings.Contains(body, "elevationRequired") {
		t.Fatalf("%d %s", code, body)
	}
	call(alice, "POST", "/api/v1/elevate", `{"password":"`+testPassword+`"}`)
	if code, body := call(alice, "PUT", "/api/v1/access", `{"groups":[{"name":"  "}]}`); code != 400 || !strings.Contains(body, "invalid") {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := call(alice, "PUT", "/api/v1/access", `{"groups":[]}`); code != 200 {
		t.Fatal(code)
	}
	if code, _ := call(bob, "GET", "/api/v1/inventory", ""); code != 401 {
		t.Fatalf("bob is still signed in: %d", code)
	}
	if _, log := call(alice, "GET", "/api/v1/operations", ""); log != "" && strings.Contains(log, testPassword) {
		t.Fatal("password in the journal")
	}
	entries := record.Recent("", 50)
	found := false
	for _, e := range entries {
		found = found || (e.Action == "access" && e.User == "alice" && e.Result == "ok")
	}
	if !found {
		t.Fatalf("the change is not in the journal: %+v", entries)
	}
}
