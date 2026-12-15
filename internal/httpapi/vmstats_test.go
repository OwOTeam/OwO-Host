package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"owohost/internal/vmstats"
	"testing"
	"time"
)

type fixedSource struct{ seconds *float64 }

func (f fixedSource) Read(string) (vmstats.Reading, error) {
	return vmstats.Reading{Seconds: *f.seconds, Instance: "1"}, nil
}

func TestVMUsageEndpoints(t *testing.T) {
	seconds := 0.0
	machines := []vmstats.Machine{
		{ID: "on", Path: "/on.vmx", VCPUs: 1, Running: true},
		{ID: "off", Path: "/off.vmx", VCPUs: 1},
	}
	sampler := vmstats.New(fixedSource{&seconds}, func() []vmstats.Machine { return machines }, vmstats.Options{})
	now := time.Now()
	sampler.Sample(t.Context(), now)
	seconds = 1
	sampler.Sample(t.Context(), now.Add(2*time.Second))
	mux := http.NewServeMux()
	RegisterVMStats(mux, sampler)
	get := func(id string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/vms/"+id+"/usage", nil))
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return rec.Code, body
	}
	code, body := get("on")
	points, _ := body["points"].([]any)
	if code != 200 || body["schemaVersion"] != float64(1) || body["available"] != true || len(points) != 1 {
		t.Fatalf("running VM: %d %v", code, body)
	}
	if code, body = get("off"); code != 200 || body["available"] != false || body["reason"] != "notRunning" {
		t.Fatalf("stopped VM: %d %v", code, body)
	}
	if code, body = get("nope"); code != 404 || body["error"] != "notFound" {
		t.Fatalf("unknown VM: %d %v", code, body)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/vms/usage", nil))
	var all struct{ Machines []vmstats.Now }
	if json.Unmarshal(rec.Body.Bytes(), &all) != nil || len(all.Machines) != 2 || all.Machines[0].Point == nil || all.Machines[1].Point != nil {
		t.Fatalf("all VMs: %s", rec.Body)
	}
}
