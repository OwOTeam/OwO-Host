package alert

import (
	"slices"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 11, 22, 0, 0, 0, time.UTC)

func vm(id, name, power string, protected bool) Machine {
	return Machine{ID: id, Name: name, Power: power, Protected: protected}
}

func inputs(now time.Time, machines ...Machine) Inputs {
	return Inputs{Now: now, Machines: machines, InventoryStatus: "connected", InventoryKnown: true, PowerDone: map[string]time.Time{}}
}

func kinds(events []Event) string {
	var parts []string
	for _, e := range events {
		parts = append(parts, e.Kind+":"+e.Key)
	}
	return strings.Join(parts, ",")
}

func TestUnexpectedStopIsReportedOnceAndResolvedOnRecovery(t *testing.T) {
	e := NewEngine()
	if got := e.Evaluate(inputs(t0, vm("1", "prod", "poweredOn", true), vm("2", "test", "poweredOff", false))); len(got) != 0 {
		t.Fatalf("the first reading only learns the state: %v", kinds(got))
	}
	got := e.Evaluate(inputs(t0.Add(5*time.Second), vm("1", "prod", "poweredOff", true), vm("2", "test", "poweredOff", false)))
	if len(got) != 1 || got[0].Kind != "firing" || got[0].Severity != Critical || !strings.Contains(got[0].Title, "prod") || !strings.Contains(got[0].Detail, "已关机") {
		t.Fatalf("%+v", got)
	}
	if again := e.Evaluate(inputs(t0.Add(10*time.Second), vm("1", "prod", "poweredOff", true))); len(again) != 0 {
		t.Fatalf("a standing alert must not repeat: %v", kinds(again))
	}
	if act := e.Active(); len(act) != 1 || act[0].Key != "vm:1" {
		t.Fatalf("%+v", act)
	}
	back := e.Evaluate(inputs(t0.Add(time.Minute), vm("1", "prod", "poweredOn", true)))
	if len(back) != 1 || back[0].Kind != "resolved" || !strings.Contains(back[0].Detail, "已恢复运行") || len(e.Active()) != 0 {
		t.Fatalf("%+v", back)
	}
}

func TestStopsDoneFromThePanelAreExpected(t *testing.T) {
	e := NewEngine()
	e.Evaluate(inputs(t0, vm("1", "prod", "poweredOn", true)))
	in := inputs(t0.Add(time.Minute), vm("1", "prod", "poweredOff", true))
	in.PowerDone["1"] = t0.Add(30 * time.Second)
	if got := e.Evaluate(in); len(got) != 0 {
		t.Fatalf("a shutdown from the panel is no emergency: %v", kinds(got))
	}
	// Starting it again and losing it hours later is a new event.
	e.Evaluate(inputs(t0.Add(2*time.Minute), vm("1", "prod", "poweredOn", true)))
	late := inputs(t0.Add(3*time.Hour), vm("1", "prod", "poweredOff", true))
	late.PowerDone["1"] = t0.Add(30 * time.Second)
	if got := e.Evaluate(late); len(got) != 1 {
		t.Fatalf("an old power action must not excuse a new stop: %v", kinds(got))
	}
}

func TestSeverityFollowsProtection(t *testing.T) {
	e := NewEngine()
	e.Evaluate(inputs(t0, vm("1", "scratch", "poweredOn", false)))
	got := e.Evaluate(inputs(t0.Add(time.Second), vm("1", "scratch", "suspended", false)))
	if len(got) != 1 || got[0].Severity != Warning || !strings.Contains(got[0].Detail, "已挂起") {
		t.Fatalf("%+v", got)
	}
}

func TestNoStopAlertsWhileTheInventoryIsUnknownOrVMsAreRemoved(t *testing.T) {
	e := NewEngine()
	unknown := inputs(t0, vm("1", "prod", "poweredOff", true))
	unknown.InventoryKnown = false
	if got := e.Evaluate(unknown); len(got) != 0 {
		t.Fatal("nothing is known yet")
	}
	e.Evaluate(inputs(t0.Add(time.Second), vm("1", "prod", "poweredOn", true)))
	if got := e.Evaluate(inputs(t0.Add(2 * time.Second))); len(got) != 0 {
		t.Fatalf("a VM that left the inventory is not a stop: %v", kinds(got))
	}
	if got := e.Evaluate(inputs(t0.Add(3*time.Second), vm("1", "prod", "poweredOff", true))); len(got) != 0 {
		t.Fatalf("a VM that returns already off was not seen running: %v", kinds(got))
	}
}

func TestInventoryOutageNeedsToLastBeforeItIsReported(t *testing.T) {
	e := NewEngine()
	down := func(at time.Time) Inputs { in := inputs(at); in.InventoryStatus = "offline"; return in }
	if got := e.Evaluate(down(t0)); len(got) != 0 {
		t.Fatalf("a blip is not worth a message: %v", kinds(got))
	}
	if got := e.Evaluate(down(t0.Add(time.Minute))); len(got) != 0 {
		t.Fatal("still inside the grace period")
	}
	got := e.Evaluate(down(t0.Add(2 * time.Minute)))
	if len(got) != 1 || got[0].Severity != Critical || !strings.Contains(got[0].Detail, "无法连接 vmrest") {
		t.Fatalf("%+v", got)
	}
	if got := e.Evaluate(down(t0.Add(5 * time.Minute))); len(got) != 0 {
		t.Fatal("no repeat")
	}
	if got := e.Evaluate(inputs(t0.Add(6 * time.Minute))); len(got) != 1 || got[0].Kind != "resolved" {
		t.Fatalf("%v", kinds(got))
	}
	// A recovery inside the grace period leaves no trace, and the timer starts over.
	e.Evaluate(down(t0.Add(10 * time.Minute)))
	e.Evaluate(inputs(t0.Add(10*time.Minute + 30*time.Second)))
	if got := e.Evaluate(down(t0.Add(11 * time.Minute))); len(got) != 0 {
		t.Fatalf("the earlier blip must not count: %v", kinds(got))
	}
	// Unconfigured and loading are not outages.
	for _, status := range []string{"unconfigured", "loading", "partial"} {
		in := inputs(t0.Add(time.Hour))
		in.InventoryStatus = status
		if got := e.Evaluate(in); len(got) != 0 {
			t.Fatalf("%s: %v", status, kinds(got))
		}
	}
}

func TestDiskAlertHasHysteresis(t *testing.T) {
	e := NewEngine()
	disk := func(at time.Time, pct float64) Inputs {
		in := inputs(at)
		in.Volumes = []Volume{{Path: "/mnt/vm-data", Percent: pct}}
		return in
	}
	if got := e.Evaluate(disk(t0, 89.9)); len(got) != 0 {
		t.Fatal("below the line")
	}
	got := e.Evaluate(disk(t0.Add(time.Second), 90.4))
	if len(got) != 1 || got[0].Kind != "firing" || !strings.Contains(got[0].Title, "/mnt/vm-data") || !strings.Contains(got[0].Detail, "90.4%") {
		t.Fatalf("%+v", got)
	}
	if got := e.Evaluate(disk(t0.Add(2*time.Second), 87)); len(got) != 0 {
		t.Fatalf("between 85 and 90 it stays firing, without noise: %v", kinds(got))
	}
	if got := e.Evaluate(disk(t0.Add(3*time.Second), 84.9)); len(got) != 1 || got[0].Kind != "resolved" {
		t.Fatalf("%v", kinds(got))
	}
	e.Evaluate(disk(t0.Add(4*time.Second), 95))
	unread := inputs(t0.Add(5 * time.Second))
	if got := e.Evaluate(unread); len(got) != 0 || len(e.Active()) != 1 {
		t.Fatalf("no reading says nothing: %v %v", kinds(got), e.Active())
	}
	unread.Volumes = []Volume{{Path: "/mnt/vm-data", Unread: true}}
	if got := e.Evaluate(unread); len(got) != 0 || len(e.Active()) != 1 {
		t.Fatalf("nor does a volume without its usage: %v %v", kinds(got), e.Active())
	}
	unread.Volumes = []Volume{}
	if got := e.Evaluate(unread); kinds(got) != "resolved:disk:/mnt/vm-data" || !strings.Contains(got[0].Detail, "不再挂载") {
		t.Fatalf("an unmounted volume ends its alert: %+v", got)
	}
}

func TestLoginBurstAlertsAndQuietsDown(t *testing.T) {
	e := NewEngine()
	fail := func(ago time.Duration, who string) LoginFailure { return LoginFailure{At: t0.Add(-ago), Client: who} }
	in := inputs(t0)
	in.LoginFailures = []LoginFailure{fail(time.Minute, "192.168.0.9"), fail(2*time.Minute, "192.168.0.9"), fail(3*time.Minute, "192.168.0.9"), fail(4*time.Minute, "192.168.0.7")}
	if got := e.Evaluate(in); len(got) != 0 {
		t.Fatal("four is below the line")
	}
	in.LoginFailures = append(in.LoginFailures, fail(5*time.Minute, "192.168.0.9"))
	got := e.Evaluate(in)
	if len(got) != 1 || !strings.Contains(got[0].Detail, "192.168.0.7、192.168.0.9") || !strings.Contains(got[0].Detail, "5 次") {
		t.Fatalf("%+v", got)
	}
	later := inputs(t0.Add(15 * time.Minute))
	later.LoginFailures = in.LoginFailures
	if got := e.Evaluate(later); len(got) != 0 {
		t.Fatalf("still within the quiet period: %v", kinds(got))
	}
	quiet := inputs(t0.Add(time.Hour))
	quiet.LoginFailures = in.LoginFailures
	if got := e.Evaluate(quiet); len(got) != 1 || got[0].Kind != "resolved" {
		t.Fatalf("%v", kinds(got))
	}
}

func TestUpdateNoticeComesOncePerVersion(t *testing.T) {
	e := NewEngine()
	in := inputs(t0)
	in.UpdateTag = "v1.1.0"
	if got := e.Evaluate(in); len(got) != 1 || got[0].Severity != Info {
		t.Fatalf("%+v", got)
	}
	if got := e.Evaluate(in); len(got) != 0 {
		t.Fatal("once")
	}
	in.UpdateTag = "v1.2.0"
	if got := kinds(e.Evaluate(in)); got != "resolved:update:v1.1.0,firing:update:v1.2.0" && got != "firing:update:v1.2.0,resolved:update:v1.1.0" {
		t.Fatalf("%s", got)
	}
	in.UpdateTag = ""
	if got := e.Evaluate(in); len(got) != 1 || got[0].Kind != "resolved" {
		t.Fatalf("%v", kinds(got))
	}
}

func TestActiveIsOrderedBySeverity(t *testing.T) {
	e := NewEngine()
	in := inputs(t0)
	in.UpdateTag = "v2"
	in.Volumes = []Volume{{Path: "/", Percent: 95}}
	in.InventoryStatus = "offline"
	e.Evaluate(in)
	in.Now = t0.Add(3 * time.Minute)
	e.Evaluate(in)
	var order []Severity
	for _, a := range e.Active() {
		order = append(order, a.Severity)
	}
	if len(order) != 3 || order[0] != Critical || order[1] != Warning || order[2] != Info {
		t.Fatalf("%v", order)
	}
}

func TestDrives(t *testing.T) {
	e := NewEngine()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	eval := func(drives ...Drive) string {
		now = now.Add(5 * time.Second)
		var out []string
		for _, ev := range e.Evaluate(Inputs{Now: now, Drives: drives}) {
			out = append(out, ev.Kind+" "+ev.Key+" "+string(ev.Severity))
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	heat := func(t int) *int { return &t }
	good := Drive{Device: "/dev/sda", Temperature: heat(40), TooHot: 55}
	if got := eval(good); got != "" {
		t.Fatal(got)
	}
	hot := good
	hot.Temperature = heat(55)
	if got := eval(hot); got != "firing smart-hot:/dev/sda warning" {
		t.Fatal(got)
	}
	hot.Temperature = heat(52)
	if got := eval(hot) + eval(); got != "" { // not cool enough; then no reading at all
		t.Fatal(got)
	}
	if got := eval(good); got != "resolved smart-hot:/dev/sda warning" {
		t.Fatal(got)
	}
	worn := good
	worn.Troubles = []string{"有读不出的扇区"}
	if got := eval(worn) + eval(worn); got != "firing smart-trouble:/dev/sda warning" {
		t.Fatal(got)
	}
	worn.Failing = true
	if got := eval(worn); got != "firing smart-failing:/dev/sda critical" || len(e.Active()) != 1 {
		t.Fatal(got)
	}
	if got := eval(Drive{Device: "/dev/sdb"}); got != "resolved smart-failing:/dev/sda critical" || len(e.Active()) != 0 {
		t.Fatalf("a drive that was replaced takes its alerts along: %s %v", got, e.Active())
	}
}

func TestPeerOfflineAndBack(t *testing.T) {
	e := NewEngine()
	at := time.Date(2026, 12, 18, 1, 0, 0, 0, time.UTC)
	in := Inputs{Now: at, InventoryKnown: true, InventoryStatus: "connected", Peers: []Peer{{ID: "a", Name: "ubuntu", Online: false}}}
	if ev := e.Evaluate(in); len(ev) != 1 || ev[0].Key != "peer:a" || ev[0].Kind != "firing" {
		t.Fatalf("%+v", ev)
	}
	in.Peers[0].Online = true
	if ev := e.Evaluate(in); len(ev) != 1 || ev[0].Kind != "resolved" {
		t.Fatalf("%+v", ev)
	}
	in.Peers[0].Online = false
	e.Evaluate(in)
	in.Peers = nil
	if ev := e.Evaluate(in); len(ev) != 1 || ev[0].Detail != "已取消配对。" {
		t.Fatalf("%+v", ev)
	}
}

func TestPeerWithANewCertificate(t *testing.T) {
	e := NewEngine()
	in := Inputs{Now: time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC), InventoryKnown: true, InventoryStatus: "connected", Peers: []Peer{{ID: "a", Name: "ubuntu"}}}
	e.Evaluate(in) // unreachable first, as while it restarts
	in.Peers[0].Changed = true
	if ev := e.Evaluate(in); len(ev) != 2 || ev[0].Key != "peer:a" || ev[0].Kind != "resolved" || ev[1].Key != "peer:a:cert" || ev[1].Kind != "firing" || ev[1].Title != "节点 ubuntu 的证书已变更" {
		t.Fatalf("%+v", ev)
	}
	in.Peers[0].Changed, in.Peers[0].Online = false, true
	if ev := e.Evaluate(in); len(ev) != 1 || ev[0].Key != "peer:a:cert" || ev[0].Kind != "resolved" {
		t.Fatalf("%+v", ev)
	}
}

func TestDNSOutageIsReportedWhenItLasts(t *testing.T) {
	e := NewEngine()
	at := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	eval := func(after time.Duration, dns *DNS) []Event {
		return e.Evaluate(Inputs{Now: at.Add(after), InventoryKnown: true, InventoryStatus: "connected", DNS: dns})
	}
	down := &DNS{Enabled: true, Upstream: true}
	if ev := eval(0, down); len(ev) != 0 {
		t.Fatalf("a restart is no outage: %+v", ev)
	}
	eval(time.Minute, nil) // the helper does not answer: nothing is judged
	if ev := eval(2*time.Minute, down); len(ev) != 1 || ev[0].Key != "dns:service" || ev[0].Severity != Critical {
		t.Fatalf("%+v", ev)
	}
	if ev := eval(3*time.Minute, &DNS{Enabled: true, Answers: true}); len(ev) != 1 || ev[0].Kind != "resolved" {
		t.Fatalf("%+v", ev)
	}
	if ev := eval(5*time.Minute, &DNS{Enabled: true, Answers: true}); len(ev) != 1 || ev[0].Key != "dns:upstream" || ev[0].Severity != Warning {
		t.Fatalf("%+v", ev)
	}
	if ev := eval(6*time.Minute, &DNS{}); len(ev) != 1 || ev[0].Kind != "resolved" || ev[0].Detail != "已停用内网 DNS。" {
		t.Fatalf("%+v", ev)
	}
}

func TestAMachineThatLeavesEndsItsAlert(t *testing.T) {
	e := NewEngine()
	e.Evaluate(inputs(t0, vm("1", "prod", "poweredOn", true)))
	e.Evaluate(inputs(t0.Add(time.Second), vm("1", "prod", "poweredOff", true)))
	if got := e.Evaluate(inputs(t0.Add(2 * time.Second))); kinds(got) != "resolved:vm:1" {
		t.Fatal(kinds(got))
	}
}

func TestAnUnreadPowerStateIsNotAStop(t *testing.T) {
	e := NewEngine()
	reading := func(at time.Time, power string) Inputs {
		in := inputs(at, vm("1", "prod", power, true))
		cpu := 99.0
		in.Thresholds = DefaultThresholds()
		in.Thresholds.VMs = map[string]VMThresholds{"1": {CPU: Rule{Enabled: true, Value: 90, Severity: Warning}}}
		in.VMUsage = []VMReading{{ID: "1", Name: "prod", Running: power == "poweredOn", PowerUnknown: power == "unknown", CPU: &cpu}}
		return in
	}
	if got := e.Evaluate(reading(t0, "poweredOn")); kinds(got) != "firing:vm-metric:1:cpu" {
		t.Fatal(kinds(got))
	}
	if got := e.Evaluate(reading(t0.Add(5*time.Second), "unknown")); len(got) != 0 {
		t.Fatal("one unanswered question:", kinds(got))
	}
	if got := e.Evaluate(reading(t0.Add(10*time.Second), "poweredOff")); kinds(got) != "firing:vm:1,resolved:vm-metric:1:cpu" {
		t.Fatal("it did stop:", kinds(got))
	}
}

func TestAMachineThePanelWorksOnIsJudgedAfterwards(t *testing.T) {
	e := NewEngine()
	at := func(s int, power string, busy bool, done ...int) []Event {
		in := inputs(t0.Add(time.Duration(s)*time.Second), Machine{ID: "1", Name: "prod", Power: power, Busy: busy})
		for _, d := range done {
			in.PowerDone["1"] = t0.Add(time.Duration(d) * time.Second)
		}
		return e.Evaluate(in)
	}
	at(0, "poweredOn", false)
	if got := at(5, "poweredOff", true); len(got) != 0 {
		t.Fatal("a revert is going on:", kinds(got))
	}
	if got := at(10, "poweredOff", false, 9); len(got) != 0 {
		t.Fatal("the panel did it:", kinds(got))
	}
	at(15, "poweredOn", false, 9)
	at(3000, "poweredOff", true, 9)
	if got := at(3005, "poweredOff", false, 9); kinds(got) != "firing:vm:1" {
		t.Fatal("it stopped during something else, such as a snapshot:", kinds(got))
	}
}

func TestRemovingWorkstationEndsTheInventoryAlert(t *testing.T) {
	e := NewEngine()
	status := func(after time.Duration, s string) []Event {
		in := inputs(t0.Add(after))
		in.InventoryStatus = s
		return e.Evaluate(in)
	}
	status(0, "offline")
	if got := status(2*time.Minute, "offline"); kinds(got) != "firing:inventory" {
		t.Fatal(kinds(got))
	}
	if got := status(3*time.Minute, "unconfigured"); kinds(got) != "resolved:inventory" {
		t.Fatal(kinds(got))
	}
	if got := status(time.Hour, "unconfigured"); len(got) != 0 {
		t.Fatal("a host without Workstation is fine:", kinds(got))
	}
}
