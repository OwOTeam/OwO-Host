package vmware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"owohost/internal/inventory"
)

// Without VMware Tools a shutdown would cut the power and a restart would wait for ever, so both are
// refused; a power off and a suspend go ahead after the question that would hang them is turned off.
func TestPowerWithoutTools(t *testing.T) {
	const check, quiet = "-T ws checkToolsState /x/Lab.vmx", "/x/Lab.vmx ConfigParams SetEntry tools.remindInstall TRUE"
	for _, tc := range []struct {
		action, tools, want string
		calls               []string
	}{
		{"shutdown", "running", "", []string{check, "PUT shutdown"}},
		{"shutdown", "unknown", "noTools", []string{check}},
		{"shutdown", "installed", "noTools", []string{check}},
		{"restart", "running", "", []string{check, "-T ws reset /x/Lab.vmx soft"}},
		{"restart", "unknown", "noTools", []string{check}},
		{"shutdown", "Error: Cannot open VM", "upstreamError", []string{check}},
		{"off", "running", "", []string{check, "PUT off"}},
		{"off", "unknown", "", []string{check, quiet, "PUT off"}},
		{"suspend", "running", "", []string{check, "PUT suspend"}},
		{"suspend", "unknown", "", []string{check, quiet, "PUT suspend"}},
		{"on", "unknown", "", []string{"PUT on"}},
	} {
		calls := filepath.Join(t.TempDir(), "calls")
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			note(calls, r.Method+" "+string(body))
			w.Write([]byte(`{"power_state":"poweredOff"}`))
		}))
		c, err := New(server.URL, "", "")
		if err != nil {
			t.Fatal(err)
		}
		c.VMRun = standIn(t, "vmrun", "vmcli").VMRun
		t.Setenv("FAKE_VMRUN", tc.tools)
		t.Setenv("FAKE_CALLS", calls)
		code := c.Power(context.Background(), inventory.Machine{ID: "1", Path: "/x/Lab.vmx"}, tc.action)
		server.Close()
		data, _ := os.ReadFile(calls)
		got := strings.Split(strings.TrimSpace(string(data)), "\n")
		if code != tc.want || !slices.Equal(got, tc.calls) {
			t.Errorf("%s with %s: %q %q, want %q %q", tc.action, tc.tools, code, got, tc.want, tc.calls)
		}
	}
}

func TestPendingPrompt(t *testing.T) {
	const (
		stop   = "2026-12-25T10:00:00Z In(05) vmx Stopping VCPU threads...\n"
		hint   = "2026-12-25T10:00:01Z In(05) vmx MsgHint: msg.tools.toolsImage\n"
		cancel = "2026-12-25T10:00:09Z In(05) vmx VUIDialogDequeue: found 0 vmdb ui connections; canceling dialogs\n"
		answer = "2026-12-25T10:00:09Z In(05) vmx MsgQuestion: msg.uuid.altered reply=2\n"
		later  = "2026-12-25T10:00:09Z In(05) vmx MsgQuestion: msg.disk.full\n"
		notice = "2026-12-25T10:00:00Z In(05) vmx MsgHint: msg.tools.toolsReminder\n"
	)
	for name, tc := range map[string]struct{ log, want string }{
		"running":                {notice, ""},
		"asked while running":    {hint + notice, ""},
		"waits":                  {notice + stop + hint, "msg.tools.toolsImage"},
		"waits, line unfinished": {stop + strings.TrimSpace(hint), "msg.tools.toolsImage"},
		"a question":             {stop + later, "msg.disk.full"},
		"answered by itself":     {stop + answer, ""},
		"released":               {stop + hint + cancel, ""},
		"gone":                   {stop + hint + "2026-12-25T10:00:09Z In(05) vmx VMX exit (0).\n", ""},
		"nobody there to ask":    {stop + "2026-12-25T10:00:01Z In(05) vmx MsgHint: msg.x (no connection)\n", ""},
	} {
		if got := pendingPrompt(strings.NewReader(tc.log)); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}

	// A log that ends so is only news while the machine still has a process.
	dir := t.TempDir()
	vmx := filepath.Join(dir, "Lab.vmx")
	os.WriteFile(filepath.Join(dir, "vmware.log"), []byte(stop+hint), 0o600)
	c := standIn(t, "vmrun")
	t.Setenv("FAKE_VMRUN", "running")
	for running, want := range map[string]string{vmx: "msg.tools.toolsImage", "/x/Other.vmx": ""} {
		t.Setenv("FAKE_RUNNING", running)
		if got := c.PendingPrompt(context.Background(), vmx); got != want {
			t.Errorf("running %s: %q, want %q", running, got, want)
		}
	}
}
