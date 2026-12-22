package ctl

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type winFixture struct {
	mu      sync.Mutex
	w       *winTask
	rec     *winRecorder
	alive   map[int]bool
	started []ChildSpec
	binary  string
	self    string
}

// winRecorder answers schtasks like the real one: tasks exist after /Create, /Run starts a
// supervisor (here: writes its pid file), /End stops it.
type winRecorder struct {
	f        *winFixture
	calls    []string
	xml      []byte
	tasks    map[string]bool
	runFail  bool
	noHelper bool // there is no OwOHostAdmin service
	stuck    bool
	disabled bool
}

func (r *winRecorder) Output(name string, args ...string) (string, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if name == "sc.exe" && args[0] == "query" && r.noHelper {
		return "1060", errors.New("no such service")
	}
	if name != "schtasks" {
		return "", nil
	}
	switch args[0] {
	case "/Create":
		raw, _ := os.ReadFile(args[slices.Index(args, "/XML")+1])
		r.xml = raw
		r.tasks[args[2]] = true
	case "/Query":
		if !r.tasks[args[2]] {
			return "ERROR", errors.New("not found")
		}
		if slices.Contains(args, "/XML") && r.disabled {
			return "<Task><Settings><Enabled>false</Enabled></Settings></Task>", nil
		}
	case "/Change":
		if !r.tasks[args[2]] {
			return "ERROR", errors.New("not found")
		}
		r.disabled = args[3] == "/DISABLE"
	case "/Delete":
		delete(r.tasks, args[2])
	case "/Run":
		if r.runFail || !r.tasks[args[2]] {
			return "ERROR", errors.New("cannot run")
		}
		os.MkdirAll(r.f.w.p("run"), 0o700)
		os.WriteFile(r.f.w.pidFile(), []byte("4321"), 0o600)
		r.f.alive[4321] = true
	case "/End":
		if !r.stuck {
			delete(r.f.alive, 4321)
		}
	}
	return "", nil
}

func (r *winRecorder) Attach(_ io.Reader, _, _ io.Writer, name string, args ...string) error {
	_, err := r.Output(name, args...)
	return err
}

func newWin(t *testing.T) *winFixture {
	t.Helper()
	f := &winFixture{alive: map[int]bool{}}
	dir := t.TempDir()
	f.binary, f.self = filepath.Join(dir, "owohost.exe"), filepath.Join(dir, "owohostctl.exe")
	os.WriteFile(f.binary, []byte("panel v1"), 0o755)
	os.WriteFile(f.self, []byte("ctl"), 0o755)
	f.rec = &winRecorder{f: f, tasks: map[string]bool{}}
	f.w = &winTask{
		run: f.rec, root: filepath.Join(dir, "OwOHost"), user: `PC\me`, self: f.self,
		protect: func(b []byte) ([]byte, error) { return slices.Clone(append([]byte("enc:"), b...)), nil },
		unprotect: func(b []byte) ([]byte, error) {
			if !bytes.HasPrefix(b, []byte("enc:")) {
				return nil, errors.New("not ours")
			}
			return b[4:], nil
		},
		alive: func(pid int) bool { return f.alive[pid] },
		kill:  func(pid int) error { delete(f.alive, pid); return nil },
		start: func(spec ChildSpec, out io.Writer) (Process, error) {
			f.mu.Lock()
			f.started = append(f.started, spec)
			f.mu.Unlock()
			io.WriteString(out, "child output of "+spec.Name+"\n")
			return &blockingProcess{done: make(chan struct{})}, nil
		},
		wait:    func(time.Duration) {},
		version: func(string) (string, error) { return "owohost v1.0.0", nil },
	}
	return f
}

type blockingProcess struct{ done chan struct{} }

func (p *blockingProcess) Wait() (int, error) { <-p.done; return 0, nil }
func (p *blockingProcess) Kill() error        { close(p.done); return nil }
func (p *blockingProcess) PID() int           { return 77 }

func vmwareConfig() Config {
	c := DefaultConfig()
	c.Source, c.Endpoint = "vmware", "http://127.0.0.1:8697"
	c.VMRestUser, c.VMRestPassword = "api", "p@ss word"
	c.Protect = []string{"Production VM"}
	return c
}

func TestWindowsInstallCreatesAHiddenLogonTaskAndKeepsTheSecretEncrypted(t *testing.T) {
	f := newWin(t)
	if err := f.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f.binary, Start: true}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(f.w.Paths().Binary); string(got) != "panel v1" {
		t.Fatalf("panel program: %q", got)
	}
	if got, _ := os.ReadFile(f.w.ctlExe()); string(got) != "ctl" {
		t.Fatalf("the task must run an installed copy of this tool: %q", got)
	}
	if !f.rec.tasks[taskName] || len(f.rec.xml) < 2 || f.rec.xml[0] != 0xFF {
		t.Fatalf("task not created with a UTF-16 file: %v", f.rec.calls)
	}
	cfgText, _ := os.ReadFile(f.w.Paths().Config)
	if strings.Contains(string(cfgText), "p@ss") {
		t.Fatalf("the password must not be in the config file:\n%s", cfgText)
	}
	secret, _ := os.ReadFile(f.w.p("config.secret"))
	if strings.Contains(string(secret), "p@ss") {
		t.Fatal("the secret file must be encrypted")
	}
	if blob, _ := base64.StdEncoding.DecodeString(string(secret)); !bytes.HasPrefix(blob, []byte("enc:")) {
		t.Fatalf("secret %q", secret)
	}
	got, err := f.w.Load()
	if err != nil || got.VMRestPassword != "p@ss word" || got.Endpoint != "http://127.0.0.1:8697" || !slices.Equal(got.Protect, []string{"Production VM"}) {
		t.Fatalf("%+v %v", got, err)
	}
	st, _ := f.w.State()
	if !st.Installed || !st.Running || st.PID != 4321 {
		t.Fatalf("%+v", st)
	}
	// Dropping the password removes the secret file.
	got.VMRestUser, got.VMRestPassword = "", ""
	if err := f.w.Save(got); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.w.p("config.secret")); err == nil {
		t.Fatal("an empty password must not leave an old secret behind")
	}
}

func TestWindowsInstallRefusesBadInput(t *testing.T) {
	f := newWin(t)
	bad := vmwareConfig()
	bad.Listen = "0.0.0.0"
	if f.w.Install(InstallOptions{Config: bad, Binary: f.binary}) == nil {
		t.Error("an invalid config must be refused")
	}
	f.w.version = func(string) (string, error) { return "", errors.New("not owohost") }
	if f.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f.binary}) == nil {
		t.Error("a program that cannot report its version must be refused")
	}
	f.w.version = func(string) (string, error) { return "owohost v1", nil }
	managed := vmwareConfig()
	managed.ManageVMRest, managed.VMRestPath = true, filepath.Join(t.TempDir(), "no-vmrest.exe")
	if err := f.w.Install(InstallOptions{Config: managed, Binary: f.binary}); err == nil || !strings.Contains(err.Error(), "vmrest") {
		t.Errorf("a missing vmrest must be named: %v", err)
	}
	if len(f.rec.tasks) != 0 {
		t.Error("nothing may be registered after a refusal")
	}
}

func TestWindowsStartStopAndStuckProcess(t *testing.T) {
	f := newWin(t)
	if err := f.w.Start(); err == nil {
		t.Fatal("starting without an installed task must fail")
	}
	f.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f.binary})
	if err := f.w.Start(); err != nil {
		t.Fatal(err)
	}
	if err := f.w.Start(); err != nil {
		t.Fatal("starting twice is harmless")
	}
	if err := f.w.Stop(); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.w.State(); st.Running {
		t.Fatal("still running after stop")
	}
	// A supervisor that ignores /End is killed.
	f.w.Start()
	f.rec.stuck = true
	if err := f.w.Stop(); err != nil || f.alive[4321] {
		t.Fatalf("stuck process: %v alive=%v", err, f.alive)
	}
	// Starting that never shows a process is reported, not waited on forever.
	f2 := newWin(t)
	f2.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f2.binary})
	f2.rec.tasks[taskName] = true
	f2.w.run = &silentRun{}
	if err := f2.w.Start(); err == nil || !strings.Contains(err.Error(), "10 秒") {
		t.Fatalf("%v", err)
	}
}

type silentRun struct{}

func (silentRun) Output(string, ...string) (string, error)                        { return "", nil }
func (silentRun) Attach(io.Reader, io.Writer, io.Writer, string, ...string) error { return nil }

func TestWindowsUpgradeAndRollbackRestartWhatWasRunning(t *testing.T) {
	f := newWin(t)
	f.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f.binary, Start: true})
	next := filepath.Join(t.TempDir(), "new.exe")
	os.WriteFile(next, []byte("panel v2"), 0o755)
	f.rec.calls = nil
	if err := f.w.Upgrade(next); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(f.w.Paths().Binary); string(got) != "panel v2" {
		t.Fatalf("%q", got)
	}
	order := strings.Join(f.rec.calls, "|")
	if !strings.Contains(order, "/End") || strings.Index(order, "/End") > strings.Index(order, "/Run") {
		t.Fatalf("stop before replacing, start after: %s", order)
	}
	if err := f.w.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(f.w.Paths().Binary); string(got) != "panel v1" {
		t.Fatalf("rollback: %q", got)
	}
	if st, _ := f.w.State(); !st.Running {
		t.Fatal("the panel was running, so it must run again")
	}
	f.w.version = func(string) (string, error) { return "", errors.New("broken") }
	if f.w.Upgrade(next) == nil {
		t.Fatal("a broken program must not replace a working one")
	}
}

func TestWindowsUninstallKeepsDataUnlessPurged(t *testing.T) {
	f := newWin(t)
	f.rec.noHelper = true
	f.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f.binary, Start: true})
	os.WriteFile(filepath.Join(f.w.Paths().Data, "password"), []byte("hash"), 0o600)
	if err := f.w.Uninstall(false); err != nil {
		t.Fatal(err)
	}
	if f.rec.tasks[taskName] {
		t.Fatal("the task must be gone")
	}
	if _, err := os.Stat(f.w.Paths().Binary); err == nil {
		t.Fatal("the program must be gone")
	}
	for _, keep := range []string{filepath.Join(f.w.Paths().Data, "password"), f.w.Paths().Config} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("%s must be kept: %v", keep, err)
		}
	}
	if err := f.w.Uninstall(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.w.root); err == nil {
		t.Fatal("purge removes everything")
	}
}

func TestRunPanelSupervisesVMRestAndThePanel(t *testing.T) {
	f := newWin(t)
	c := vmwareConfig()
	c.ManageVMRest = true
	vmrest := filepath.Join(t.TempDir(), "vmrest.exe")
	os.WriteFile(vmrest, []byte("x"), 0o755)
	c.VMRestPath = vmrest
	if err := f.w.Install(InstallOptions{Config: c, Binary: f.binary}); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.w.RunPanel(ctx) }()
	deadline := time.After(5 * time.Second)
	for {
		if raw, err := os.ReadFile(f.w.Paths().Logs); err == nil && strings.Contains(string(raw), "child output of owohost") {
			break
		}
		select {
		case <-deadline:
			t.Fatal("children did not start")
		case <-time.After(20 * time.Millisecond):
		}
	}
	if pid, _ := os.ReadFile(f.w.pidFile()); string(pid) != strconv.Itoa(os.Getpid()) {
		t.Fatalf("pid file %q", pid)
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.w.pidFile()); err == nil {
		t.Fatal("the pid file must be removed on exit")
	}
	names := []string{}
	var panel ChildSpec
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.started {
		names = append(names, s.Name)
		if s.Name == "owohost" {
			panel = s
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"owohost", "vmrest"}) {
		t.Fatalf("children %v", names)
	}
	env := strings.Join(panel.Env, "|")
	for _, want := range []string{"OWOHOST_SUPERVISED=1", "OWOHOST_VMREST_USER=api", "OWOHOST_VMREST_PASSWORD=p@ss word"} {
		if !strings.Contains(env, want) {
			t.Errorf("missing %s in %s", want, env)
		}
	}
	args := strings.Join(panel.Args, " ")
	if !strings.Contains(args, "-source vmware") || !strings.Contains(args, "-data "+f.w.Paths().Data) || !strings.Contains(args, "-protect Production VM") {
		t.Errorf("args %s", args)
	}
	if strings.Contains(strings.Join(f.rec.calls, " "), "p@ss") {
		t.Error("the password must never appear on a command line")
	}
}

func TestRunPanelRefusesASecondSupervisor(t *testing.T) {
	f := newWin(t)
	f.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f.binary, Start: true})
	if err := f.w.RunPanel(context.Background()); err == nil || !strings.Contains(err.Error(), "4321") {
		t.Fatalf("%v", err)
	}
}

func TestTailFileShowsTheLastLinesAndFollows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owohost.log")
	os.WriteFile(path, []byte("one\ntwo\nthree\nfour\n"), 0o600)
	var out bytes.Buffer
	if err := tailFile(context.Background(), path, 2, false, &out); err != nil || out.String() != "three\nfour\n" {
		t.Fatalf("%q %v", out.String(), err)
	}
	if err := tailFile(context.Background(), filepath.Join(t.TempDir(), "none"), 2, false, io.Discard); err == nil {
		t.Fatal("a missing log must say so")
	}
	ctx, stop := context.WithCancel(context.Background())
	var live safeBuffer
	done := make(chan struct{})
	go func() { tailFile(ctx, path, 1, true, &live); close(done) }()
	time.Sleep(100 * time.Millisecond)
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("five\n")
	f.Close()
	deadline := time.After(3 * time.Second)
	for !strings.Contains(live.String(), "five") {
		select {
		case <-deadline:
			t.Fatalf("follow did not see the new line: %q", live.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
	stop()
	<-done
}

type safeBuffer struct {
	mu  chan struct{}
	buf bytes.Buffer
}

func (b *safeBuffer) lock() func() {
	if b.mu == nil {
		b.mu = make(chan struct{}, 1)
	}
	b.mu <- struct{}{}
	return func() { <-b.mu }
}
func (b *safeBuffer) Write(p []byte) (int, error) { defer b.lock()(); return b.buf.Write(p) }
func (b *safeBuffer) String() string              { defer b.lock()(); return b.buf.String() }

func TestWindowsAutostartCanBeTurnedOffAndOn(t *testing.T) {
	f := newWin(t)
	if err := f.w.SetAutostart(false); err == nil {
		t.Fatal("without a task there is nothing to change")
	}
	f.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f.binary})
	if st, _ := f.w.State(); !st.Enabled {
		t.Fatal("a fresh install starts at logon")
	}
	if err := f.w.SetAutostart(false); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.w.State(); st.Enabled || !st.Installed {
		t.Fatalf("%+v", st)
	}
	if err := f.w.SetAutostart(true); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.w.State(); !st.Enabled {
		t.Fatal("enabling must show")
	}
	// Installing with the switch off leaves the task registered but disabled.
	g := newWin(t)
	g.w.Install(InstallOptions{Config: vmwareConfig(), Binary: g.binary, NoAutostart: true})
	if st, _ := g.w.State(); st.Enabled || !st.Installed {
		t.Fatalf("%+v", st)
	}
}

func TestWindowsKeepsAlertWebhooksEncryptedAndReadsTheOldSecretFormat(t *testing.T) {
	f := newWin(t)
	c := vmwareConfig()
	c.AlertWebhooks = []string{"wecom=https://qyapi.example/send?key=SECRET-KEY"}
	if err := f.w.Install(InstallOptions{Config: c, Binary: f.binary}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"config.json", "config.secret"} {
		raw, _ := os.ReadFile(f.w.p(name))
		if strings.Contains(string(raw), "SECRET-KEY") {
			t.Fatalf("%s holds the key in plain text", name)
		}
	}
	got, err := f.w.Load()
	if err != nil || !slices.Equal(got.AlertWebhooks, c.AlertWebhooks) || got.VMRestPassword != "p@ss word" {
		t.Fatalf("%+v %v", got, err)
	}
	// Webhooks alone are enough to keep the secret file; none at all removes it.
	got.VMRestUser, got.VMRestPassword = "", ""
	f.w.Save(got)
	if again, _ := f.w.Load(); !slices.Equal(again.AlertWebhooks, c.AlertWebhooks) {
		t.Fatalf("%+v", again)
	}
	got.AlertWebhooks = nil
	f.w.Save(got)
	if _, err := os.Stat(f.w.p("config.secret")); err == nil {
		t.Fatal("nothing secret is left, so the file must go")
	}
	// A secret file from before webhooks existed holds just the password.
	old, _ := f.w.protect([]byte("old password"))
	os.WriteFile(f.w.p("config.secret"), []byte(base64.StdEncoding.EncodeToString(old)), 0o600)
	if legacy, _ := f.w.Load(); legacy.VMRestPassword != "old password" || len(legacy.AlertWebhooks) != 0 {
		t.Fatalf("%+v", legacy)
	}
	// The supervisor hands the addresses to the panel through its environment.
	c2 := vmwareConfig()
	c2.AlertWebhooks = []string{"text=http://192.168.0.5/x"}
	f.w.Save(c2)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.w.RunPanel(ctx) }()
	deadline := time.After(5 * time.Second)
	for {
		f.mu.Lock()
		n := len(f.started)
		f.mu.Unlock()
		if n > 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("the panel did not start")
		case <-time.After(20 * time.Millisecond):
		}
	}
	stop()
	<-done
	f.mu.Lock()
	defer f.mu.Unlock()
	if env := strings.Join(f.started[0].Env, "|"); !strings.Contains(env, "OWOHOST_ALERT_WEBHOOKS=text=http://192.168.0.5/x") {
		t.Fatalf("%s", env)
	}
	if strings.Contains(strings.Join(f.started[0].Args, " "), "192.168.0.5") {
		t.Fatal("not on the command line")
	}
}
