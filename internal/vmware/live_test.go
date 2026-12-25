//go:build linux

package vmware

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestARunningMachineIsReadWithoutAskingVMRest(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	on, off := filepath.Join(dir, "on", "on.vmx"), filepath.Join(dir, "off", "off.vmx")
	log := filepath.Join(dir, "on", "vmware.log")
	write(on, "displayName = \"Lab\"\nmemsize = \"2048\"\nnumvcpus = \"4\"\n")
	write(off, "memsize = \"512\"\n")
	write(log, "vmx PowerOn\n")
	proc := filepath.Join(dir, "proc")
	write(filepath.Join(proc, "7", "cmdline"), "/usr/lib/vmware/bin/vmware-vmx\x00-@\x00duplex=3\x00"+on+"\x00")
	was := processes
	processes = proc
	t.Cleanup(func() { processes = was })

	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		switch {
		case r.URL.Path == "/api/vms":
			w.Write([]byte(`[{"id":"A","path":` + strconv.Quote(on) + `},{"id":"B","path":` + strconv.Quote(off) + `}]`))
		case strings.HasSuffix(r.URL.Path, "/power"):
			w.Write([]byte(`{"power_state":"poweredOff"}`))
		default:
			w.Write([]byte(`{"cpu":{"processors":1},"memory":512}`))
		}
	}))
	defer server.Close()
	client, err := New(server.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	power := func() string {
		t.Helper()
		asked = nil
		rows, status := client.Read(t.Context())
		if status != "connected" || len(rows) != 2 || rows[1].Power != "poweredOff" {
			t.Fatal(status, rows)
		}
		if m := rows[0]; m.Name != "Lab" || *m.CPU != 4 || *m.Memory != 2048 {
			t.Fatal(m.Name, *m.CPU, *m.Memory)
		}
		if slices.ContainsFunc(asked, func(path string) bool { return strings.HasPrefix(path, "/api/vms/A") }) {
			t.Fatal("vmrest was asked about the running machine:", asked)
		}
		return rows[0].Power
	}
	appendLog := func(text string) {
		t.Helper()
		f, err := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(text); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct{ adds, want string }{
		{"", "poweredOn"},
		{"Vix: VMAutomation_Pause: pause = TRUE\n", "paused"},
		{"", "paused"},
		{"Vix: VigorVMAutomationPause: pause = FAL", "paused"}, // half a line
		{"SE\n", "poweredOn"},
		{"Vix: VigorVMAutomationPause: pause = TRUE\n", "paused"},
	} {
		appendLog(step.adds)
		if got := power(); got != step.want {
			t.Fatalf("after %q: %s, want %s", step.adds, got, step.want)
		}
	}
	// The next power-on starts a new log.
	if err := os.Rename(log, filepath.Join(dir, "on", "vmware-0.log")); err != nil {
		t.Fatal(err)
	}
	write(log, "vmx PowerOn\n")
	if got := power(); got != "poweredOn" {
		t.Fatal("a new log:", got)
	}
}
