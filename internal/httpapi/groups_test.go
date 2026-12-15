package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"owohost/internal/groups"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"strings"
	"testing"
)

func TestMachinesMoveBetweenGroups(t *testing.T) {
	monitor := inventory.New("mock", &stub{})
	monitor.Refresh(context.Background())
	dir := t.TempDir()
	store, _ := groups.Open(dir)
	record := journal.Open("")
	mux := http.NewServeMux()
	Register(mux, monitor, nil, nil, store, true)
	RegisterGroups(mux, monitor, store, record)
	call := func(status int, contains, method, path, body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		if rec.Code != status || !strings.Contains(rec.Body.String(), contains) {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	var g groups.Group
	json.Unmarshal([]byte(call(200, "生产", "POST", "/api/v1/groups", `{"name":"生产"}`)), &g)
	call(409, "groupExists", "POST", "/api/v1/groups", `{"name":"生产"}`)
	call(400, "groupName", "POST", "/api/v1/groups", `{"name":" "}`)
	call(200, "ok", "PUT", "/api/v1/vms/1/group", `{"group":"`+g.ID+`"}`)
	call(404, "notFound", "PUT", "/api/v1/vms/nope/group", `{"group":""}`)
	call(404, "notFound", "PUT", "/api/v1/vms/1/group", `{"group":"nope"}`)
	call(200, `"group":"`+g.ID+`"`, "GET", "/api/v1/inventory", "")
	call(200, "ok", "PUT", "/api/v1/groups/"+g.ID, `{"name":"线上"}`)
	call(200, "ok", "DELETE", "/api/v1/groups/"+g.ID, "")
	call(200, `"group":""`, "GET", "/api/v1/inventory", "")
	var got []string
	for _, e := range record.Recent("", 10) {
		got = append(got, e.Action+" "+e.VM+" "+e.Detail)
	}
	if want := "delete 线上 ,rename 生产 线上,move prod 生产,create 生产 "; strings.Join(got, ",") != want {
		t.Fatalf("%q", got)
	}
}
