package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/power"
)

type stuckMachine struct {
	prompt string
	ended  int
	frees  bool // ending the process drops the prompt
}

func (s *stuckMachine) PendingPrompt(context.Context, string) string { return s.prompt }
func (s *stuckMachine) EndProcess(string) string {
	s.ended++
	if s.frees {
		s.prompt = ""
	}
	return ""
}

// Releasing restarts vmrest; ending a protected machine's process needs its name. Nothing is done to
// a machine that waits for no answer.
func TestReleaseStuckMachine(t *testing.T) {
	wait, step := releaseWait, releaseStep
	releaseWait, releaseStep = 20*time.Millisecond, time.Millisecond
	defer func() { releaseWait, releaseStep = wait, step }()
	monitor := inventory.New("mock", &stub{})
	monitor.Refresh(context.Background())
	driver, record := &stuckMachine{}, journal.Open("")
	managed, restartFrees, restarts := true, true, 0
	mux := http.NewServeMux()
	RegisterStuck(mux, monitor, driver, func() bool {
		if !managed {
			return false
		}
		restarts++
		if restartFrees {
			driver.prompt = ""
		}
		return true
	}, power.New(&stub{}, []string{"prod"}), record)
	call := func(method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	expect := func(status int, contains, path, body string) {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		if got, answer := call(method, "/api/v1/vms/"+path, body); got != status || !strings.Contains(answer, contains) {
			t.Fatalf("%s %s: %d %s", path, body, got, answer)
		}
	}
	const release, end = `{"action":"release"}`, `{"action":"end","confirm":"prod"}`
	expect(200, `"prompt":""`, "1/prompt", "")
	expect(404, "notFound", "2/prompt", "")
	expect(409, "notStuck", "1/release", release)
	expect(400, "invalidAction", "1/release", `{"action":"off"}`)
	driver.prompt = "msg.tools.toolsImage"
	expect(200, `"prompt":"msg.tools.toolsImage"`, "1/prompt", "")
	expect(400, "confirmRequired", "1/release", `{"action":"end"}`)
	if restarts != 0 || driver.ended != 0 {
		t.Fatal("acted before it should:", restarts, driver.ended)
	}
	expect(200, `"result":"ok"`, "1/release", release)

	driver.prompt, restartFrees = "msg.x", false
	expect(409, "stillStuck", "1/release", release)
	driver.frees = true
	expect(200, `"result":"ok"`, "1/release", end)

	driver.prompt, managed = "msg.x", false
	expect(409, "vmrestUnmanaged", "1/release", release)
	if restarts != 2 || driver.ended != 1 {
		t.Fatal(restarts, driver.ended)
	}
	if got := record.Recent("1", 1); len(got) != 1 || got[0].Action != "release" || got[0].Result != "vmrestUnmanaged" {
		t.Fatalf("%+v", got)
	}
}
