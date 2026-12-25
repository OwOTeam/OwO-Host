package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"owohost/internal/entry"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/power"
	"owohost/internal/schedule"
)

// Schedules need a login from this site and the password again; a scheduled stop of a protected
// machine is confirmed when it is set up, and runs are journaled as the scheduler's.
func TestSchedulesAreGuarded(t *testing.T) {
	machine := &stub{}
	monitor := inventory.New("mock", machine)
	monitor.Refresh(context.Background())
	var woken []string
	gate, record := testGate(), journal.Open("")
	s := &Schedules{Gate: gate, Machines: monitor, Operations: power.New(machine, []string{"prod"}), Record: record,
		Wake: func(mac string) error { woken = append(woken, mac); return nil }}
	s.Store, _ = schedule.Open(t.TempDir(), s.Run)
	mux := http.NewServeMux()
	RegisterSchedules(mux, s)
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
		return string(data)
	}
	stop := `{"name":"night","kind":"vm","vmId":"1","action":"shutdown","at":"23:00","days":[1,2,3,4,5],"enabled":true}`
	wake := `{"mac":"aa:bb:cc:dd:ee:ff"}`
	expect(401, "loginRequired", "GET", "/api/v1/schedules", "")
	expect(401, "loginRequired", "POST", "/api/v1/schedules", stop)
	expect(401, "loginRequired", "POST", "/api/v1/schedules/wake", wake)
	expect(200, "", "POST", "/api/v1/login", signIn)
	expect(403, "elevationRequired", "POST", "/api/v1/schedules", stop)
	expect(403, "elevationRequired", "POST", "/api/v1/schedules/wake", wake)
	expect(200, "", "POST", "/api/v1/elevate", `{"password":"long enough password"}`)
	origin = "http://evil.example"
	expect(403, "", "POST", "/api/v1/schedules", stop)
	origin = ""

	expect(400, "confirmRequired", "POST", "/api/v1/schedules", stop)
	var task schedule.Task
	json.Unmarshal([]byte(expect(200, `"vmName":"prod"`, "POST", "/api/v1/schedules", strings.Replace(stop, `"enabled":true`, `"enabled":true,"confirm":"prod"`, 1))), &task)
	expect(200, `"next":{"`+task.ID+`":"`, "GET", "/api/v1/schedules", "")
	expect(200, `"name":"start"`, "POST", "/api/v1/schedules", `{"name":"start","kind":"vm","vmId":"1","action":"on","at":"07:00","days":[1],"enabled":true}`)
	expect(404, "notFound", "POST", "/api/v1/schedules", `{"name":"x","kind":"vm","vmId":"9","action":"on","at":"07:00","days":[1]}`)
	expect(400, "invalid", "POST", "/api/v1/schedules", `{"name":"x","kind":"wol","mac":"nas","at":"07:00","days":[1]}`)
	expect(200, `"night"`, "GET", "/api/v1/schedules", "")
	expect(200, "ok", "POST", "/api/v1/schedules/wake", wake)
	expect(400, "invalid", "POST", "/api/v1/schedules/wake", `{"mac":"nas"}`)

	// A run uses the confirmation given when the task was set up.
	if code := s.Run(context.Background(), task); code != "" || machine.applied[0] != "shutdown" {
		t.Fatalf("run: %q %v", code, machine.applied)
	}
	if e := record.Recent("", 1)[0]; e.User != "schedule" || e.Kind != "power" || e.VM != "prod" || e.Result != "ok" {
		t.Fatalf("journal: %+v", e)
	}
	expect(200, "", "DELETE", "/api/v1/schedules/"+task.ID, "")
	expect(404, "notFound", "DELETE", "/api/v1/schedules/"+task.ID, "")
	if len(woken) != 1 || woken[0] != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("woken %v", woken)
	}
}

// A task due while the host starts waits for the first look at the machines.
func TestATaskWaitsForTheFirstReading(t *testing.T) {
	limit, step := firstReading, firstReadingStep
	defer func() { firstReading, firstReadingStep = limit, step }()
	firstReading, firstReadingStep = 5*time.Second, time.Millisecond
	machine := &stub{}
	monitor := inventory.New("mock", machine)
	s := &Schedules{Machines: monitor, Operations: power.New(machine, nil), Record: journal.Open("")}
	task := schedule.Task{Kind: "vm", VMID: "1", VMName: "prod", Action: "shutdown"}
	go func() {
		time.Sleep(20 * time.Millisecond)
		monitor.Refresh(context.Background())
	}()
	if code := s.Run(context.Background(), task); code != "" || len(machine.applied) != 1 {
		t.Fatal(code, machine.applied)
	}
	task.VMID = "gone"
	firstReading = time.Hour
	if code := s.Run(context.Background(), task); code != "notFound" {
		t.Fatal("once they were read there is nothing to wait for:", code)
	}
	s.Machines, firstReading = inventory.New("mock", machine), 10*time.Millisecond
	if code := s.Run(context.Background(), task); code != "offline" {
		t.Fatal(code)
	}
}

// Without Workstation no machine is listed: its tasks can still be paused and deleted, not resumed.
func TestTasksOfAMissingMachineCanBePaused(t *testing.T) {
	gate, record := testGate(), journal.Open("")
	s := &Schedules{Gate: gate, Machines: inventory.New("vmware", nil), Record: record}
	s.Store, _ = schedule.Open(t.TempDir(), s.Run)
	kept, err := s.Store.Put(schedule.Task{Name: "night", Kind: "vm", VMID: "1", VMName: "prod", Action: "shutdown", At: "23:00", Days: []int{1}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterSchedules(mux, s)
	server := httptest.NewServer(Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	send := func(method, path, body string) int {
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		res, err := browser.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	send("POST", "/api/v1/login", signIn)
	path := "/api/v1/schedules/" + kept.ID
	if code := send("PUT", path, `{"kind":"vm","vmId":"1","enabled":false}`); code != 403 {
		t.Fatalf("without the password: %d", code)
	}
	send("POST", "/api/v1/elevate", `{"password":"long enough password"}`)
	if code := send("PUT", path, `{"kind":"vm","vmId":"1","enabled":false,"name":"changed"}`); code != 200 {
		t.Fatalf("pause: %d", code)
	}
	if got := s.Store.List()[0]; got.Enabled || got.Name != "night" || got.VMName != "prod" || got.Action != "shutdown" {
		t.Fatalf("pausing changes nothing else: %+v", got)
	}
	if code := send("PUT", path, `{"name":"night","kind":"vm","vmId":"1","action":"shutdown","at":"23:00","days":[1],"enabled":true}`); code != 404 {
		t.Fatalf("resume: %d", code)
	}
	if code := send("DELETE", path, ""); code != 200 || len(s.Store.List()) != 0 {
		t.Fatalf("delete: %d", code)
	}
}
