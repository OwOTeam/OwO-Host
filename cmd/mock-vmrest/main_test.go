package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"owohost/internal/inventory"
	"owohost/internal/vmware"
	"testing"
)

func TestScenarios(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		count        int
	}{{"steady", "connected", 3}, {"empty", "connected", 0}, {"missing", "partial", 3}, {"auth", "unauthorized", 0}, {"timeout", "offline", 0}} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(handler(tc.name))
			defer server.Close()
			client, e := vmware.New(server.URL, "", "")
			if e != nil {
				t.Fatal(e)
			}
			rows, status := client.Read(context.Background())
			if status != tc.status || len(rows) != tc.count {
				t.Fatalf("status %s; %d machines", status, len(rows))
			}
			if tc.name == "steady" && (rows[1].Name != "Windows Studio" || rows[0].Power != "poweredOn" || rows[0].CPU == nil || *rows[0].CPU != 4) {
				t.Fatal(rows)
			}
			if tc.name == "missing" && (!rows[1].Partial || rows[1].Power != "unknown" || rows[0].Partial) {
				t.Fatal(rows)
			}
		})
	}
}
func TestPowerChanges(t *testing.T) {
	server := httptest.NewServer(handler("steady"))
	defer server.Close()
	client, _ := vmware.New(server.URL, "", "")
	ctx := context.Background()
	m := inventory.Machine{ID: "vm-02"}
	for _, step := range []struct{ action, state string }{{"on", "poweredOn"}, {"suspend", "suspended"}, {"on", "poweredOn"}, {"shutdown", "poweredOff"}} {
		if code := client.Power(ctx, m, step.action); code != "" {
			t.Fatal(step.action, code)
		}
		if state, code := client.PowerState(ctx, m.ID); state != step.state || code != "" {
			t.Fatal(step.action, state, code)
		}
	}
	if code := client.Power(ctx, m, "restart"); code != "unsupported" {
		t.Fatal(code)
	}
}
func TestRetainAndRecover(t *testing.T) {
	var current = http.NewServeMux()
	current.Handle("/", handler("steady"))
	fail := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.WriteHeader(503)
			return
		}
		current.ServeHTTP(w, r)
	}))
	defer server.Close()
	client, _ := vmware.New(server.URL, "", "")
	monitor := inventory.New("mock", client)
	ctx := context.Background()
	monitor.Refresh(ctx)
	before := monitor.Snapshot()
	fail = true
	monitor.Refresh(ctx)
	stale := monitor.Snapshot()
	if stale.Status != "upstreamError" || stale.Updated != before.Updated || len(stale.Machines) != 3 {
		t.Fatal(stale)
	}
	fail = false
	monitor.Refresh(ctx)
	if monitor.Snapshot().Status != "connected" {
		t.Fatal("did not recover")
	}
}
