package diskhealth

import (
	"context"
	"slices"
	"testing"
)

const hdd = `{"smartctl":{"exit_status":0},"device":{"name":"/dev/sda","type":"sat","protocol":"ATA"},"model_name":"TOSHIBA HDWD120","serial_number":"X1",
"user_capacity":{"bytes":2000398934016},"logical_block_size":512,"rotation_rate":7200,"smart_status":{"passed":true},"temperature":{"current":36},"power_on_time":{"hours":41230},
"ata_smart_attributes":{"table":[{"id":5,"raw":{"value":8}},{"id":197,"raw":{"value":0}},{"id":198,"raw":{"value":0}}]},
"ata_device_statistics":{"pages":[{"number":1,"table":[{"name":"Logical Sectors Written","value":1000}]}]}}`

const nvme = `{"device":{"name":"/dev/nvme0","type":"nvme","protocol":"NVMe"},"model_name":"GIGABYTE","serial_number":"N1","nvme_total_capacity":256060514304,
"smart_status":{"passed":true},"temperature":{"current":44},"power_on_time":{"hours":900},
"nvme_smart_health_information_log":{"critical_warning":0,"available_spare":100,"available_spare_threshold":10,"percentage_used":3,"data_units_written":2000,"media_errors":0}}`

func parse(t *testing.T, out string) Disk {
	t.Helper()
	d, err := Parse("/dev/x", out)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestHealthyDrives(t *testing.T) {
	d := parse(t, "warning: something\n"+hdd)
	if d.Kind != "hdd" || d.Level != OK || *d.Temperature != 36 || *d.PowerOnHours != 41230 || *d.Written != 512000 || d.Capacity != 2000398934016 {
		t.Fatalf("%+v", d)
	}
	if !slices.Equal(d.Problems, []string{ProblemReallocated}) {
		t.Fatalf("old replaced sectors are mentioned, not judged: %v", d.Problems)
	}
	n := parse(t, nvme)
	if n.Kind != "nvme" || n.Level != OK || *n.Wear != 3 || *n.Spare != 100 || *n.Written != 1_024_000_000 || n.Capacity != 256060514304 || len(n.Problems) != 0 {
		t.Fatalf("%+v", n)
	}
}

func TestProblemsAreJudged(t *testing.T) {
	for name, x := range map[string]struct {
		out, level string
		problems   []string
	}{
		"failing":  {`{"rotation_rate":0,"smart_status":{"passed":false}}`, Critical, []string{ProblemFailing}},
		"pending":  {`{"rotation_rate":5400,"smart_status":{"passed":true},"ata_smart_attributes":{"table":[{"id":197,"raw":{"value":3}}]}}`, Warning, []string{ProblemPending}},
		"hot hdd":  {`{"rotation_rate":7200,"smart_status":{"passed":true},"temperature":{"current":58}}`, Warning, []string{ProblemHot}},
		"warm ssd": {`{"rotation_rate":0,"smart_status":{"passed":true},"temperature":{"current":58}}`, OK, nil},
		"worn": {`{"smart_status":{"passed":true},"nvme_smart_health_information_log":{"available_spare":4,"available_spare_threshold":10,"percentage_used":104}}`,
			Critical, []string{ProblemSpare, ProblemWear}},
		"silent usb": {`{"smartctl":{"messages":[{"string":"/dev/sdx: Unknown USB bridge"}]}}`, Unknown, nil},
	} {
		d := parse(t, x.out)
		if d.Level != x.level || !slices.Equal(d.Problems, append([]string{}, x.problems...)) {
			t.Errorf("%s: %s %v", name, d.Level, d.Problems)
		}
	}
	if _, err := Parse("/dev/x", "Permission denied"); err == nil {
		t.Error("no JSON is no answer")
	}
}

func TestScanAndArguments(t *testing.T) {
	found := ParseScan(`{"devices":[{"name":"/dev/sda","type":"scsi"},{"name":"/dev/nvme0","type":"nvme"},{"name":"/dev/bus/0","type":"megaraid,4"},{"name":"-x","type":"scsi"}]}`)
	if len(found) != 3 {
		t.Fatalf("%v", found)
	}
	for i, want := range [][]string{{"devstat", "/dev/sda"}, {"-A", "/dev/nvme0"}, {"megaraid,4", "/dev/bus/0"}} {
		if args := Args(found[i]); !slices.Equal(args[len(args)-2:], want) || slices.Contains(args, "-a") {
			t.Errorf("%v", args)
		}
	}
}

func TestASleepingDriveKeepsItsValues(t *testing.T) {
	awake, _ := Parse("/dev/sda", hdd)
	asleep, _ := Parse("/dev/sda", `{"smartctl":{"messages":[{"string":"Device is in STANDBY mode, exit(2)"}]}}`)
	answer := Report{Installed: true, Disks: []Disk{awake}}
	code := ""
	m := NewMonitor(func(context.Context) (Report, string) { return answer, code })
	m.Refresh(t.Context())
	answer = Report{Installed: true, Disks: []Disk{asleep}}
	m.Refresh(t.Context())
	if d := m.View().Disks[0]; !d.Standby || d.Model != "TOSHIBA HDWD120" || d.Level != OK || d.Temperature != nil {
		t.Fatalf("%+v", d)
	}
	code = "agentOff"
	if m.Refresh(t.Context()) || m.View().Code != "agentOff" || len(m.View().Disks) != 1 {
		t.Fatalf("%+v", m.View())
	}
}
