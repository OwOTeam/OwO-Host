package sysevents

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func line(id string, at time.Time, priority int, unit, transport, message string) string {
	return fmt.Sprintf(`{"__CURSOR":%q,"__REALTIME_TIMESTAMP":"%d","_BOOT_ID":"b1","PRIORITY":"%d","SYSLOG_IDENTIFIER":"prog","UNIT":%q,"_TRANSPORT":%q,"MESSAGE":%s}`+"\n",
		id, at.UnixMicro(), priority, unit, transport, message)
}

func TestRepeatedErrorsAreOneLine(t *testing.T) {
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	var noisy strings.Builder
	for i := range 50 {
		noisy.WriteString(line(fmt.Sprint("n", i), base.Add(time.Duration(i)*time.Second), 3, "crs.service", "journal", fmt.Sprintf(`"crs.service: start %d failed"`, i)))
	}
	disk := line("k1", base.Add(-time.Hour), 3, "", "kernel", `"I/O error, dev sda, sector 1234"`)
	crit := line("c1", base.Add(-2*time.Hour), 2, "", "syslog", `[111,107,255]`)
	out := "-- hint --\n" + noisy.String() + disk
	r := FromJournal([]string{crit, disk, out + crit}, "")
	if len(r.Events) != 3 || r.Since != nil {
		t.Fatalf("%+v", r)
	}
	if e := r.Events[0]; e.Level != "critical" || e.Source != "prog" || e.Count != 1 || !strings.HasPrefix(e.Message, "ok") {
		t.Fatalf("critical comes first, counted once: %+v", e)
	}
	if e := r.Events[1]; e.Source != "crs.service" || e.Count != 50 || e.Message != "crs.service: start 49 failed" || !e.First.Equal(base) {
		t.Fatalf("%+v", e)
	}
	if e := r.Events[2]; e.Source != "kernel" || e.Count != 1 {
		t.Fatalf("an entry in two queries counts once: %+v", e)
	}
}

func TestUncleanStartsAreCountedPerBoot(t *testing.T) {
	// What journald writes: one remark for each log file.
	out := `{"_BOOT_ID":"b1","__REALTIME_TIMESTAMP":"1796490777840887","MESSAGE":"File system.journal corrupted or uncleanly shut down, renaming and replacing."}
{"_BOOT_ID":"b1","__REALTIME_TIMESTAMP":"1796490789121185","MESSAGE":"File user-1001.journal corrupted or uncleanly shut down, renaming and replacing."}
{"_BOOT_ID":"b2","__REALTIME_TIMESTAMP":"1796590789121185","MESSAGE":"File system.journal corrupted or uncleanly shut down, renaming and replacing."}
`
	r := FromJournal(nil, out)
	if len(r.Unclean) != 2 || !r.Unclean[0].After(r.Unclean[1]) || r.Unclean[1].UnixMicro() != 1796490777840887 {
		t.Fatalf("%+v", r.Unclean)
	}
}

func TestWindowsEvents(t *testing.T) {
	out := `[{"id":41,"level":1,"source":"Microsoft-Windows-Kernel-Power","record":"System 9","time":"2026-12-14T08:00:00.0000000Z","message":"The system has rebooted without cleanly shutting down first."},
{"id":6008,"level":2,"source":"EventLog","record":"System 8","time":"2026-12-14T08:00:05.0000000Z","message":"The previous system shutdown was unexpected."},
{"id":6008,"level":2,"source":"EventLog","record":"System 8","time":"2026-12-14T08:00:05.0000000Z","message":"The previous system shutdown was unexpected."},
{"id":7000,"level":2,"source":"Service Control Manager","record":"System 7","time":"2026-12-13T08:00:00.0000000Z","message":"The X service failed to start."}]`
	r, err := FromWindows(out)
	if err != nil || len(r.Unclean) != 1 || len(r.Events) != 2 || r.Events[0].Level != "critical" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err := FromWindows(""); err != nil || r.Events == nil || r.Unclean == nil {
		t.Fatalf("no errors is an empty report: %+v %v", r, err)
	}
}
