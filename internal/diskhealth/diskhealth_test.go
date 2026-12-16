package diskhealth

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const hdd = `{"smartctl":{"exit_status":0},"device":{"name":"/dev/sda","type":"sat","protocol":"ATA"},"model_name":"TOSHIBA HDWD120","serial_number":"X1",
"firmware_version":"MS2OA8C0","sata_version":{"string":"SATA 3.0","value":63},"interface_speed":{"max":{"string":"6.0 Gb/s"},"current":{"string":"3.0 Gb/s"}},
"form_factor":{"ata_value":2,"name":"3.5 inches"},
"user_capacity":{"bytes":2000398934016},"logical_block_size":512,"rotation_rate":7200,"smart_status":{"passed":true},"temperature":{"current":36},"power_on_time":{"hours":41230},
"power_cycle_count":1520,
"ata_smart_attributes":{"table":[{"id":1,"name":"Raw_Read_Error_Rate","value":100,"worst":100,"thresh":50,"when_failed":"","flags":{"prefailure":true},"raw":{"value":0,"string":"0"}},
{"id":5,"name":"Reallocated_Sector_Ct","value":100,"worst":100,"thresh":50,"when_failed":"","flags":{"prefailure":true},"raw":{"value":8,"string":"8"}},
{"id":194,"name":"Temperature_Celsius","value":111,"worst":98,"thresh":0,"when_failed":"","flags":{"prefailure":false},"raw":{"value":167503724580,"string":"36 (Min/Max 19/45)"}},
{"id":197,"raw":{"value":0}},{"id":198,"raw":{"value":0}},{"id":199,"name":"UDMA_CRC_Error_Count","value":200,"worst":200,"thresh":0,"raw":{"value":2,"string":"2"}}]},
"ata_device_statistics":{"pages":[{"number":1,"table":[{"name":"Logical Sectors Written","value":1000},{"name":"Logical Sectors Read","value":3000}]}]},
"ata_smart_self_test_log":{"standard":{"revision":1,"table":[{"type":{"value":1,"string":"Short offline"},"status":{"value":0,"string":"Completed without error","passed":true},"lifetime_hours":41200},
{"type":{"value":2,"string":"Extended offline"},"status":{"value":121,"string":"Completed: read failure","remaining_percent":10,"passed":false},"lifetime_hours":40100}],"count":2}}}`

const nvme = `{"device":{"name":"/dev/nvme0","type":"nvme","protocol":"NVMe"},"model_name":"GIGABYTE","serial_number":"N1","firmware_version":"EDFM00.2","nvme_version":{"string":"1.3","value":66304},
"nvme_total_capacity":256060514304,"smart_status":{"passed":true},"temperature":{"current":44},"power_on_time":{"hours":900},"power_cycle_count":310,
"nvme_smart_health_information_log":{"critical_warning":0,"available_spare":100,"available_spare_threshold":10,"percentage_used":3,"data_units_read":5000,"data_units_written":2000,
"power_cycles":310,"unsafe_shutdowns":12,"media_errors":0,"num_err_log_entries":40,"warning_temp_time":7,"critical_comp_time":0},
"nvme_self_test_log":{"current_self_test_operation":{"value":0,"string":"No self-test in progress"},
"table":[{"self_test_code":{"value":1,"string":"Short"},"self_test_result":{"value":0,"string":"Completed without error"},"power_on_hours":880}]}}`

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

func TestDetails(t *testing.T) {
	d := parse(t, hdd)
	if d.Firmware != "MS2OA8C0" || d.Interface != "SATA 3.0" || d.LinkSpeed != "6.0 Gb/s" || d.LinkSpeedNow != "3.0 Gb/s" || d.FormFactor != "3.5 inches" ||
		*d.RPM != 7200 || *d.PowerCycles != 1520 || *d.Read != 1_536_000 || *d.CRCErrors != 2 || d.UnsafeShutdowns != nil {
		t.Fatalf("%+v", d)
	}
	if len(d.Attributes) != 6 {
		t.Fatalf("every attribute is listed: %+v", d.Attributes)
	}
	if a := d.Attributes[2]; a.ID != 194 || a.Worst != 98 || a.Raw != "36 (Min/Max 19/45)" || a.Prefailure {
		t.Fatalf("smartctl's reading of the raw value is kept: %+v", a)
	}
	if a := d.Attributes[3]; a.Raw != "0" {
		t.Fatalf("a raw value without text is shown as a number: %+v", a)
	}
	if !slices.Equal(d.SelfTests, []SelfTest{{"Short offline", "Completed without error", true, 41200}, {"Extended offline", "Completed: read failure", false, 40100}}) {
		t.Fatalf("%+v", d.SelfTests)
	}

	n := parse(t, nvme)
	if n.Firmware != "EDFM00.2" || n.Interface != "NVMe 1.3" || n.RPM != nil || *n.Read != 2_560_000_000 || *n.PowerCycles != 310 || *n.UnsafeShutdowns != 12 ||
		*n.ErrorLog != 40 || *n.WarmMinutes != 7 || *n.HotMinutes != 0 || len(n.Attributes) != 0 {
		t.Fatalf("%+v", n)
	}
	if !slices.Equal(n.SelfTests, []SelfTest{{"Short", "Completed without error", true, 880}}) {
		t.Fatalf("%+v", n.SelfTests)
	}

	var long strings.Builder
	for i := range MaxSelfTests + 5 {
		fmt.Fprintf(&long, `,{"type":{"string":"Short offline"},"status":{"passed":true},"lifetime_hours":%d}`, 100-i)
	}
	many := parse(t, `{"ata_smart_self_test_log":{"standard":{"table":[`+long.String()[1:]+`]}}}`)
	if len(many.SelfTests) != MaxSelfTests || many.SelfTests[0].Hours != 100 {
		t.Fatalf("only the newest are kept: %+v", many.SelfTests)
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
	for i, want := range [][]string{{"devstat", "/dev/sda"}, {"selftest", "/dev/nvme0"}, {"megaraid,4", "/dev/bus/0"}} {
		if args := Args(found[i]); !slices.Equal(args[len(args)-2:], want) || slices.Contains(args, "-a") || !slices.Contains(args, "selftest") {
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
