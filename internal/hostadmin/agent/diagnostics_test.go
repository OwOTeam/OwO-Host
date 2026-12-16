package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"owohost/internal/services"
	"owohost/internal/sysevents"
)

func TestDrivesAreReadWithFixedArguments(t *testing.T) {
	a, f, _ := newAgent(t)
	a.Paths.Smartctl = "smartctl"
	if _, answer := call(t, a, "GET", "/v1/disks", ""); answer["installed"] != false {
		t.Fatalf("%v", answer)
	}
	f.has["smartctl"] = true
	f.answers["smartctl --scan -j"] = `{"devices":[{"name":"/dev/sda","type":"scsi"},{"name":"/dev/sdb","type":"scsi"}]}`
	f.answers["smartctl -j -n standby -H -i -A -l selftest -l devstat /dev/sda"] = `{"model_name":"TOSHIBA","rotation_rate":7200,"smart_status":{"passed":true}}`
	// smartctl exits with a status for harmless reasons; the answer still counts.
	f.fail = map[string]string{"smartctl -j -n standby -H -i -A -l selftest -l devstat /dev/sdb": "no JSON"}
	code, answer := call(t, a, "GET", "/v1/disks", "")
	disks := answer["disks"].([]any)
	if code != 200 || len(disks) != 2 || disks[0].(map[string]any)["level"] != "ok" || disks[1].(map[string]any)["level"] != "unknown" {
		t.Fatalf("%d %v", code, answer)
	}
}

func TestEventsComeFromTheJournal(t *testing.T) {
	a, f, _ := newAgent(t)
	if _, answer := call(t, a, "GET", "/v1/events", ""); answer["error"] != "noJournal" {
		t.Fatalf("%v", answer)
	}
	f.has["journalctl"] = true
	f.answers["journalctl "+strings.Join(sysevents.JournalQueries[2], " ")] = `{"__CURSOR":"1","__REALTIME_TIMESTAMP":"1796490777840887","PRIORITY":"3","UNIT":"x.service","MESSAGE":"broken"}`
	f.fail = map[string]string{"journalctl " + strings.Join(sysevents.UncleanQuery, " "): "-- No entries --"}
	_, answer := call(t, a, "GET", "/v1/events", "")
	if events := answer["events"].([]any); len(events) != 1 || events[0].(map[string]any)["source"] != "x.service" {
		t.Fatalf("%v", answer)
	}
}

func TestOnlyAllowedServicesAreControlled(t *testing.T) {
	a, f, p := newAgent(t)
	f.answers["systemctl "+strings.Join(services.UnitArgs, " ")] = `[{"unit":"nginx.service","load":"loaded","active":"active","sub":"running","description":"Web"},{"unit":"ssh.service","load":"loaded","active":"active","sub":"running","description":"SSH"}]`
	f.answers["systemctl "+strings.Join(services.FileArgs, " ")] = `[]`
	if code, answer := call(t, a, "POST", "/v1/services/nginx.service", `{"action":"stop"}`); code != 403 || answer["error"] != "notAllowed" {
		t.Fatalf("%d %v", code, answer)
	}
	if err := services.SetAllowed(p.State, []string{"nginx.service", "gone.service"}); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		"/v1/services/ssh.service":            `{"action":"stop"}`,
		"/v1/services/owohost-guests.service": `{"action":"stop"}`,
		"/v1/services/--now":                  `{"action":"stop"}`,
		"/v1/services/nginx.service":          `{"action":"mask"}`,
	} {
		if code, answer := call(t, a, "POST", path, body); code == 200 {
			t.Errorf("%s %s was accepted: %v", path, body, answer)
		}
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "systemctl") && !strings.Contains(c, "list-unit") {
			t.Fatalf("nothing may have run: %v", f.calls)
		}
	}
	if code, answer := call(t, a, "POST", "/v1/services/nginx", `{"action":"restart"}`); code != 200 || !f.ran("systemctl restart -- nginx.service") {
		t.Fatalf("%d %v %v", code, answer, f.calls)
	}
	_, answer := call(t, a, "GET", "/v1/services", "")
	var got []string
	for _, s := range answer["services"].([]any) {
		one := s.(map[string]any)
		mark := ""
		if one["allowed"] == true {
			mark = "*"
		}
		got = append(got, one["name"].(string)+mark)
	}
	if strings.Join(got, " ") != "gone.service* nginx.service* ssh.service" {
		t.Fatalf("%v", got)
	}
	if code, _ := call(t, a, "GET", "/v1/services/ssh.service/logs", ""); code != 403 {
		t.Fatal("logs are for allowed services too")
	}
	f.fail = map[string]string{"systemctl start -- nginx.service": "Job for nginx.service failed."}
	if _, answer := call(t, a, "POST", "/v1/services/nginx.service", `{"action":"start"}`); answer["error"] != "actionFailed" || !strings.Contains(answer["detail"].(string), "failed") {
		t.Fatalf("%v", answer)
	}
}

func TestVMCountersAreOnlyThoseOfVMs(t *testing.T) {
	a, _, _ := newAgent(t)
	a.Paths.Proc = t.TempDir()
	for pid, comm := range map[string]string{"10": "vmware-vmx", "11": "bash"} {
		dir := filepath.Join(a.Paths.Proc, pid)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "comm"), []byte(comm+"\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "io"), []byte("rchar: 1\nwchar: 2\nsyscr: 3\nsyscw: 4\nread_bytes: 4096\nwrite_bytes: 8192\ncancelled_write_bytes: 0\n"), 0o400)
	}
	_, answer := call(t, a, "GET", "/v1/vmio", "")
	if len(answer) != 1 || answer["10"].(map[string]any)["write"] != float64(8192) {
		t.Fatalf("%v", answer)
	}
}
