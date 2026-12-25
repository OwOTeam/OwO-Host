package ctl

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"
)

// fakeProcess exits with the next status from a script, immediately.
type fakeProcess struct {
	pid  int
	exit chan int
}

func (p *fakeProcess) Wait() (int, error) { return <-p.exit, nil }
func (p *fakeProcess) Kill() error        { p.exit <- 137; return nil }
func (p *fakeProcess) PID() int           { return p.pid }

func TestSupervisorRestartsWithGrowingPauses(t *testing.T) {
	var mu sync.Mutex
	var sleeps []time.Duration
	var starts int
	clock := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	ctx, stop := context.WithCancel(context.Background())
	var log bytes.Buffer
	s := &Supervisor{
		Specs: []ChildSpec{{Name: "panel"}},
		Log:   &log, Min: 2 * time.Second, Max: 10 * time.Second, Healthy: time.Minute,
		Now: func() time.Time { mu.Lock(); defer mu.Unlock(); return clock },
		Sleep: func(_ context.Context, d time.Duration) {
			mu.Lock()
			sleeps = append(sleeps, d)
			mu.Unlock()
		},
		Start: func(ChildSpec, io.Writer) (Process, error) {
			mu.Lock()
			defer mu.Unlock()
			starts++
			p := &fakeProcess{pid: 100 + starts, exit: make(chan int, 2)}
			switch starts {
			case 1, 2, 3, 4:
				p.exit <- 1 // keeps failing at once
			case 5:
				p.exit <- RestartCode // asks to start again right away
			case 6, 7:
				p.exit <- 1 // the new program fails at once: it must not start in a tight loop
			case 8:
				clock = clock.Add(2 * time.Minute) // ran a long time, then failed
				p.exit <- 1
			default:
				go stop() // the next start is the last
			}
			return p, nil
		},
	}
	s.Run(ctx)
	mu.Lock()
	defer mu.Unlock()
	want := []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 10 * time.Second, 2 * time.Second, 4 * time.Second, 2 * time.Second}
	if len(sleeps) != len(want) {
		t.Fatalf("pauses %v, want %v", sleeps, want)
	}
	for i := range want {
		if sleeps[i] != want[i] {
			t.Fatalf("pauses %v, want %v", sleeps, want)
		}
	}
	if !strings.Contains(log.String(), "panel exited with status 75") || !strings.Contains(log.String(), "panel stopped") {
		t.Fatalf("log:\n%s", log.String())
	}
}

func TestSupervisorReportsAChildThatCannotStart(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	var log bytes.Buffer
	s := &Supervisor{
		Specs: []ChildSpec{{Name: "vmrest"}}, Log: &log, Min: time.Second, Max: time.Second, Healthy: time.Minute,
		Now:   time.Now,
		Sleep: func(context.Context, time.Duration) { stop() },
		Start: func(ChildSpec, io.Writer) (Process, error) { return nil, errors.New("file not found") },
	}
	s.Run(ctx)
	if !strings.Contains(log.String(), "vmrest did not start: file not found") {
		t.Fatalf("log:\n%s", log.String())
	}
}

func TestRotatingWriterKeepsOneOlderFile(t *testing.T) {
	dir := t.TempDir()
	w := &RotatingWriter{Path: filepath.Join(dir, "owohost.log"), Max: 20}
	defer w.Close()
	for i := 0; i < 5; i++ {
		if _, err := w.Write([]byte("0123456789ABCDEF\n")); err != nil {
			t.Fatal(err)
		}
	}
	old, err := os.ReadFile(w.Path + ".1")
	if err != nil || len(old) == 0 {
		t.Fatalf("no rotated file: %v", err)
	}
	if _, err := os.Stat(w.Path + ".2"); err == nil {
		t.Fatal("only one older copy is kept")
	}
	cur, _ := os.ReadFile(w.Path)
	if len(cur) == 0 || len(cur) > 3*17 {
		t.Fatalf("current log is %d bytes", len(cur))
	}
}

func TestTaskXMLEscapesAndIsUTF16(t *testing.T) {
	xml := TaskXML(`PC\me & co`, `C:\Users\me\owo "vm"\owohostctl.exe`, "run-panel", `C:\Users\me\owo "vm"`)
	for _, want := range []string{"<LogonTrigger>", "<Hidden>true</Hidden>", "InteractiveToken", "LeastPrivilege",
		"PC\\me &amp; co", "&#34;vm&#34;", "<Arguments>run-panel</Arguments>", "<Priority>5</Priority>", "<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>"} {
		if !strings.Contains(xml, want) {
			t.Errorf("missing %s in\n%s", want, xml)
		}
	}
	raw := UTF16LE("é中")
	if raw[0] != 0xFF || raw[1] != 0xFE {
		t.Fatal("a byte order mark is needed")
	}
	units := make([]uint16, 0, (len(raw)-2)/2)
	for i := 2; i < len(raw); i += 2 {
		units = append(units, uint16(raw[i])|uint16(raw[i+1])<<8)
	}
	if string(utf16.Decode(units)) != "é中" {
		t.Fatal("round trip failed")
	}
}

type fakeService struct {
	state State
	paths Paths
}

func (f fakeService) Name() string                                     { return "fake" }
func (f fakeService) Paths() Paths                                     { return f.paths }
func (f fakeService) VMUser() string                                   { return "vmadmin" }
func (f fakeService) State() (State, error)                            { return f.state, nil }
func (f fakeService) Install(InstallOptions) error                     { return nil }
func (f fakeService) Uninstall(bool) error                             { return nil }
func (f fakeService) SetAutostart(bool) error                          { return nil }
func (f fakeService) Start() error                                     { return nil }
func (f fakeService) Stop() error                                      { return nil }
func (f fakeService) Restart() error                                   { return nil }
func (f fakeService) RestartRunning() error                            { return nil }
func (f fakeService) Logs(context.Context, int, bool, io.Writer) error { return nil }
func (f fakeService) Load() (Config, error)                            { return Config{}, nil }
func (f fakeService) Save(Config) error                                { return nil }
func (f fakeService) Upgrade(string) error                             { return nil }
func (f fakeService) Rollback() error                                  { return nil }
func (f fakeService) Migrate(string, io.Writer) (bool, error)          { return false, nil }

func find(checks []Check, name string) Check {
	for _, c := range checks {
		if c.Name == name {
			return c
		}
	}
	return Check{}
}

func TestDoctorSaysWhatIsWrong(t *testing.T) {
	data := t.TempDir()
	binary := filepath.Join(t.TempDir(), "owohost")
	cfg := DefaultConfig()
	cfg.Source, cfg.Endpoint, cfg.Listen = "vmware", "http://127.0.0.1:8697", "192.168.1.10"
	probes := Probes{
		Health:      func(string) Health { return Health{Err: "connection refused"} },
		Dial:        func(string) error { return errors.New("refused") },
		Stat:        func(path string) error { _, err := os.Stat(path); return err },
		Version:     func(string) (string, error) { return "owohost v1.0.0", nil },
		VMRest:      func(string, string, string, string) (string, string) { return "offline", "connection refused" },
		Workstation: func() bool { return true },
	}
	svc := fakeService{paths: Paths{Binary: binary, Data: data}, state: State{}}

	got := Diagnose(svc, cfg, probes)
	for name, want := range map[string]Level{"程序文件": Fail, "服务": Fail, "面板响应": Warn, "vmrest": Fail, "受保护的虚拟机": Warn} {
		if c := find(got, name); c.Level != want {
			t.Errorf("%s: %+v, want %s", name, c, want)
		}
	}
	if find(got, "服务").Fix == "" || find(got, "vmrest").Fix == "" {
		t.Error("a failure must say what to do")
	}
	if find(got, "vmrest").Repair != RepairVMRestRestart || find(got, "服务").Repair != "" {
		t.Errorf("doctor must offer the repairs it can do and none it cannot: %+v", got)
	}

	// Everything in order.
	os.WriteFile(binary, []byte("x"), 0o755)
	cfg.Protect = []string{"prod"}
	probes.Health = func(u string) Health { return Health{OK: true} }
	probes.Dial = func(string) error { return nil }
	probes.VMRest = func(_, user, password, owner string) (string, string) {
		if owner != "vmadmin" { // doctor may run as root: vmrest belongs to the panel's user
			return "offline", "vmrest of " + owner
		}
		if user == "api" && password == "Good-pw1" {
			return "", ""
		}
		return "unauthorized", "HTTP 401"
	}
	cfg.VMRestUser, cfg.VMRestPassword = "api", "Good-pw1"
	svc.state = State{Installed: true, Enabled: true, Running: true}
	for _, c := range Diagnose(svc, cfg, probes) {
		if c.Level != OK {
			t.Errorf("%+v", c)
		}
	}

	// Running but silent is a failure, a taken port is called out.
	probes.Health = func(string) Health { return Health{Err: "timeout"} }
	if c := find(Diagnose(svc, cfg, probes), "面板响应"); c.Level != Fail {
		t.Errorf("%+v", c)
	}
	svc.state = State{Installed: true}
	if c := find(Diagnose(svc, cfg, probes), "面板响应"); c.Level != Warn || !strings.Contains(c.Detail, "占用") {
		t.Errorf("%+v", c)
	}
	// vmrest is signed in to, not just looked at: a wrong or missing account is a failure.
	cfg.VMRestPassword = "Wrong-pw1"
	if c := find(Diagnose(svc, cfg, probes), "vmrest"); c.Level != Fail || c.Repair != RepairVMRestAccount || !strings.Contains(c.Detail, "api") {
		t.Errorf("%+v", c)
	}
	cfg.VMRestUser, cfg.VMRestPassword = "", ""
	if c := find(Diagnose(svc, cfg, probes), "vmrest"); c.Level != Fail || !strings.Contains(c.Detail, "还没有") {
		t.Errorf("%+v", c)
	}

	// Workstation is optional: no warning, only what it takes to add it, and no vmrest or protection check.
	probes.Workstation = func() bool { return false }
	got = Diagnose(svc, cfg, probes)
	if c := find(got, "VMware"); c.Level != Info || !strings.Contains(c.Detail, "可选") || !strings.Contains(c.Detail, "owohostctl install") {
		t.Errorf("%+v", c)
	}
	if c := find(got, "vmrest"); c.Name != "" {
		t.Errorf("vmrest is not checked without Workstation: %+v", c)
	}
	cfg.Protect = nil
	if c := find(Diagnose(svc, cfg, probes), "受保护的虚拟机"); c.Name != "" {
		t.Errorf("without Workstation there is no machine to protect: %+v", c)
	}
}
