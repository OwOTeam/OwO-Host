package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"owovm/internal/ctl"
)

type fakeSvc struct {
	cfg       ctl.Config
	state     ctl.State
	paths     ctl.Paths
	installed *ctl.InstallOptions
	calls     []string
	saved     int
	failSave  error
	name      string
}

func (f *fakeSvc) Name() string {
	if f.name != "" {
		return f.name
	}
	return "fake"
}
func (f *fakeSvc) Paths() ctl.Paths          { return f.paths }
func (f *fakeSvc) State() (ctl.State, error) { return f.state, nil }
func (f *fakeSvc) Install(o ctl.InstallOptions) error {
	f.installed = &o
	f.state = ctl.State{Installed: true, Enabled: true}
	f.cfg = o.Config
	return nil
}
func (f *fakeSvc) Uninstall(purge bool) error {
	f.calls = append(f.calls, "uninstall")
	if purge {
		f.calls = append(f.calls, "purge")
	}
	return nil
}
func (f *fakeSvc) SetAutostart(on bool) error {
	f.calls = append(f.calls, "autostart "+strconv.FormatBool(on))
	f.state.Enabled = on
	return nil
}
func (f *fakeSvc) Start() error {
	f.calls = append(f.calls, "start")
	f.state.Running = true
	return nil
}
func (f *fakeSvc) Stop() error {
	f.calls = append(f.calls, "stop")
	f.state.Running = false
	return nil
}
func (f *fakeSvc) Restart() error { f.calls = append(f.calls, "restart"); return nil }
func (f *fakeSvc) Logs(_ context.Context, n int, follow bool, out io.Writer) error {
	io.WriteString(out, "log lines: "+string(rune('0'+n/100))+"\n")
	return nil
}
func (f *fakeSvc) Load() (ctl.Config, error) {
	if !f.state.Installed {
		return ctl.Config{}, errors.New("not installed")
	}
	return f.cfg, nil
}
func (f *fakeSvc) Save(c ctl.Config) error {
	if f.failSave != nil {
		return f.failSave
	}
	f.saved++
	f.cfg = c
	return nil
}
func (f *fakeSvc) Upgrade(b string) error { f.calls = append(f.calls, "upgrade "+b); return nil }
func (f *fakeSvc) Rollback() error        { f.calls = append(f.calls, "rollback"); return nil }
func (f *fakeSvc) Passwd(io.Reader, io.Writer, io.Writer) error {
	f.calls = append(f.calls, "passwd")
	return nil
}

func newApp(t *testing.T, state ctl.State) (*app, *fakeSvc, *bytes.Buffer) {
	t.Helper()
	cfg := ctl.DefaultConfig()
	cfg.Source, cfg.Endpoint = "vmware", "http://127.0.0.1:8697"
	data := t.TempDir()
	f := &fakeSvc{cfg: cfg, state: state, paths: ctl.Paths{Binary: filepath.Join(data, "owovm"), Data: data, Config: filepath.Join(data, "cfg")}}
	var out bytes.Buffer
	return &app{
		svc: f, in: strings.NewReader(""), out: &out, errOut: &out,
		probes: ctl.Probes{
			Health:  func(string) ctl.Health { return ctl.Health{OK: true, AuthRequired: true} },
			Dial:    func(string) error { return nil },
			Stat:    func(string) error { return nil },
			Version: func(string) (string, error) { return "owovm v1.2.3", nil },
		},
	}, f, &out
}

func TestStatusReportsStateAndAnswer(t *testing.T) {
	a, _, out := newApp(t, ctl.State{Installed: true, Enabled: true, Running: true, PID: 99})
	if err := a.run(context.Background(), []string{"status"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"运行中（进程 99）", "自启      是", "owovm v1.2.3", "http://127.0.0.1:8780", "正常，需要登录"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	a, _, out = newApp(t, ctl.State{})
	a.run(context.Background(), []string{"status"})
	if !strings.Contains(out.String(), "未安装") || !strings.Contains(out.String(), "owovmctl install") {
		t.Errorf("%s", out)
	}
}

func TestStartStopRestartAndReassurance(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true})
	for _, c := range []string{"start", "stop", "restart"} {
		if err := a.run(context.Background(), []string{c}); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(f.calls, ",") != "start,stop,restart" {
		t.Fatalf("%v", f.calls)
	}
	if strings.Count(out.String(), "不影响运行中的虚拟机") != 2 {
		t.Errorf("stopping and restarting must say the VMs are untouched:\n%s", out)
	}
}

func TestConfigSetValidatesBeforeSaving(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true})
	run := func(args ...string) error { return a.run(context.Background(), append([]string{"config"}, args...)) }
	if err := run("set", "port", "9001"); err != nil || f.cfg.Port != 9001 || f.saved != 1 {
		t.Fatalf("%v %+v", err, f.cfg)
	}
	if err := run("set", "update-check", "false"); err != nil || f.cfg.UpdateCheck {
		t.Fatalf("%v", err)
	}
	if err := run("protect", "add", "Production VM"); err != nil {
		t.Fatal(err)
	}
	run("protect", "add", "Production VM")
	if len(f.cfg.Protect) != 1 {
		t.Fatalf("adding twice must not duplicate: %v", f.cfg.Protect)
	}
	if err := run("host", "add", "vmhost.lan"); err != nil || f.cfg.Hosts[0] != "vmhost.lan" {
		t.Fatalf("%v %v", err, f.cfg.Hosts)
	}
	if err := run("protect", "rm", "nothing"); err == nil {
		t.Error("removing a name that is not there must say so")
	}
	if err := run("protect", "rm", "Production VM"); err != nil || len(f.cfg.Protect) != 0 {
		t.Fatalf("%v %v", err, f.cfg.Protect)
	}
	saved := f.saved
	for _, bad := range [][]string{{"set", "listen", "0.0.0.0"}, {"set", "port", "abc"}, {"set", "port", "70000"}, {"set", "nope", "1"}, {"set", "update-check", "maybe"}, {"set", "source", "vmwre"}, {"protect", "add", `bad"name`}, {"set", "port"}} {
		if err := run(bad...); err == nil {
			t.Errorf("%v must be refused", bad)
		}
	}
	if f.saved != saved {
		t.Error("a refused change must not be saved")
	}
	out.Reset()
	if err := run("set", "listen", "192.168.1.10"); err != nil || !strings.Contains(out.String(), "管理员密码") {
		t.Errorf("a LAN address needs the password warning: %v\n%s", err, out)
	}
	out.Reset()
	f.state.Running = true
	run("set", "port", "9002")
	if !strings.Contains(out.String(), "owovmctl restart") {
		t.Errorf("a running panel needs the restart hint:\n%s", out)
	}
	out.Reset()
	run()
	if !strings.Contains(out.String(), "9002") || strings.Contains(out.String(), "secret") {
		t.Errorf("%s", out)
	}
}

func TestConfigNeverPrintsThePassword(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true})
	f.cfg.VMRestUser, f.cfg.VMRestPassword = "api", "hunter2"
	a.run(context.Background(), []string{"config"})
	if strings.Contains(out.String(), "hunter2") || !strings.Contains(out.String(), "******") {
		t.Fatalf("%s", out)
	}
}

func TestInstallBuildsOptionsFromFlags(t *testing.T) {
	a, f, _ := newApp(t, ctl.State{})
	binary := filepath.Join(t.TempDir(), "owovm")
	os.WriteFile(binary, []byte("x"), 0o755)
	t.Setenv("OWOVM_VMREST_USER", "api")
	t.Setenv("OWOVM_VMREST_PASSWORD", "pw")
	err := a.run(context.Background(), []string{"install", "-binary", binary, "-source", "vmware", "-endpoint", "http://127.0.0.1:8697",
		"-port", "9000", "-protect", "A B", "-protect", "C", "-host", "x.lan", "-vm-user", "vmadmin", "-vm-dir", "/vm", "-no-start"})
	if err != nil || f.installed == nil {
		t.Fatalf("%v", err)
	}
	o := f.installed
	if o.Binary != binary || o.Start || o.VMUser != "vmadmin" || len(o.VMDirs) != 1 || o.Config.Port != 9000 ||
		len(o.Config.Protect) != 2 || o.Config.VMRestUser != "api" || o.Config.VMRestPassword != "pw" {
		t.Fatalf("%+v", o)
	}
	if err := a.run(context.Background(), []string{"install", "-port"}); err == nil {
		t.Error("a bad flag must be reported")
	}
}

func TestInstallKeepsEarlierSettingsWhenReinstalling(t *testing.T) {
	a, f, _ := newApp(t, ctl.State{Installed: true})
	f.cfg.Port, f.cfg.Protect = 9100, []string{"prod"}
	a.run(context.Background(), []string{"install", "-no-start", "-binary", "x"})
	if f.installed.Config.Port != 9100 || f.installed.Config.Protect[0] != "prod" {
		t.Fatalf("%+v", f.installed.Config)
	}
}

func TestUninstallAsksUnlessToldNotTo(t *testing.T) {
	a, f, _ := newApp(t, ctl.State{Installed: true})
	if err := a.run(context.Background(), []string{"uninstall"}); err == nil || len(f.calls) != 0 {
		t.Fatalf("a script must not uninstall without -yes: %v %v", err, f.calls)
	}
	if err := a.run(context.Background(), []string{"uninstall", "-yes", "-purge"}); err != nil || strings.Join(f.calls, ",") != "uninstall,purge" {
		t.Fatalf("%v %v", err, f.calls)
	}
}

func TestUpgradeRollbackLogsAndUsage(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true})
	ctx := context.Background()
	if err := a.run(ctx, []string{"upgrade", "new.exe"}); err != nil || f.calls[0] != "upgrade new.exe" {
		t.Fatalf("%v %v", err, f.calls)
	}
	if err := a.run(ctx, []string{"upgrade"}); !errors.Is(err, errUsage) {
		t.Fatalf("%v", err)
	}
	a.run(ctx, []string{"rollback"})
	a.run(ctx, []string{"logs", "-n", "300"})
	if !strings.Contains(out.String(), "log lines: 3") {
		t.Errorf("%s", out)
	}
	if err := a.run(ctx, []string{"explode"}); !errors.Is(err, errUsage) {
		t.Fatalf("%v", err)
	}
	out.Reset()
	a.run(ctx, []string{"url"})
	if strings.TrimSpace(out.String()) != "http://127.0.0.1:8780" {
		t.Errorf("%q", out)
	}
	out.Reset()
	a.run(ctx, nil)
	if !strings.Contains(out.String(), "owovmctl install") {
		t.Errorf("without a terminal, no arguments prints the help:\n%s", out)
	}
}

func TestDoctorFailsWhenSomethingNeedsDoing(t *testing.T) {
	a, _, out := newApp(t, ctl.State{})
	a.probes.Stat = func(string) error { return errors.New("missing") }
	err := a.run(context.Background(), []string{"doctor"})
	if err == nil || !strings.Contains(out.String(), "怎么办") || !strings.Contains(out.String(), "[失败]") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestMenuRunsTheChosenAction(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true})
	a.interactive = true
	a.in = strings.NewReader("2\n3\n99\n0\n")
	if err := a.menu(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.calls, ",") != "start,stop" || !strings.Contains(out.String(), "没有这个选项") {
		t.Fatalf("%v\n%s", f.calls, out)
	}
}

func TestRunPanelOnlyWorksWhereTheServiceSupportsIt(t *testing.T) {
	a, _, _ := newApp(t, ctl.State{})
	if err := a.run(context.Background(), []string{"run-panel"}); err == nil {
		t.Fatal("a service without a supervisor must say so")
	}
}

func TestAutostartCommand(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true, Enabled: true})
	ctx := context.Background()
	a.run(ctx, []string{"autostart"})
	if !strings.Contains(out.String(), "开机自启： 是") {
		t.Fatalf("%s", out)
	}
	out.Reset()
	if err := a.run(ctx, []string{"autostart", "off"}); err != nil || f.state.Enabled || !strings.Contains(out.String(), "只是下次开机不会自动启动") {
		t.Fatalf("%v\n%s", err, out)
	}
	out.Reset()
	if err := a.run(ctx, []string{"autostart", "on"}); err != nil || !f.state.Enabled {
		t.Fatalf("%v", err)
	}
	if strings.Contains(out.String(), "登录") {
		t.Errorf("the Windows note belongs to the Windows service only:\n%s", out)
	}
	f.name = "计划任务"
	out.Reset()
	a.run(ctx, []string{"autostart", "on"})
	if !strings.Contains(out.String(), "自动登录") {
		t.Errorf("Windows needs the sign-in explanation:\n%s", out)
	}
	if err := a.run(ctx, []string{"autostart", "maybe"}); !errors.Is(err, errUsage) {
		t.Fatalf("%v", err)
	}
	a2, _, _ := newApp(t, ctl.State{})
	if err := a2.run(ctx, []string{"autostart", "status"}); err == nil {
		t.Fatal("without an installation there is nothing to show")
	}
	// Install honours -autostart=false.
	b, g, _ := newApp(t, ctl.State{})
	b.run(ctx, []string{"install", "-no-start", "-binary", "x", "-source", "none", "-autostart=false"})
	if g.installed == nil || !g.installed.NoAutostart {
		t.Fatalf("%+v", g.installed)
	}
}

func TestAlertChannelsAreAddedListedAndRemovedWithoutShowingTheKey(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true})
	ctx := context.Background()
	run := func(args ...string) error { return a.run(ctx, append([]string{"config", "alert"}, args...)) }
	if err := run("add", "wecom=https://qyapi.weixin.qq.com/send?key=SECRET-KEY"); err != nil {
		t.Fatal(err)
	}
	if err := run("add", "https://hooks.example/other"); err != nil || len(f.cfg.AlertWebhooks) != 2 {
		t.Fatalf("%v %v", err, f.cfg.AlertWebhooks)
	}
	if err := run("add", "wecom=https://qyapi.weixin.qq.com/send?key=SECRET-KEY"); err == nil {
		t.Error("the same channel twice must be refused")
	}
	for _, bad := range []string{"telegram=https://x", "nonsense"} {
		if err := run("add", bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	out.Reset()
	run("list")
	if !strings.Contains(out.String(), "wecom · qyapi.weixin.qq.com") || !strings.Contains(out.String(), "json · hooks.example") {
		t.Fatalf("%s", out)
	}
	for _, shown := range []string{"SECRET-KEY", "send?key"} {
		if strings.Contains(out.String(), shown) {
			t.Fatalf("the address holds a key and must stay hidden:\n%s", out)
		}
	}
	out.Reset()
	a.run(ctx, []string{"config"})
	if strings.Contains(out.String(), "SECRET-KEY") || !strings.Contains(out.String(), "告警渠道 1") {
		t.Fatalf("%s", out)
	}
	if err := run("rm", "5"); err == nil {
		t.Error("an unknown number must be refused")
	}
	if err := run("rm", "1"); err != nil || len(f.cfg.AlertWebhooks) != 1 || !strings.Contains(f.cfg.AlertWebhooks[0], "hooks.example") {
		t.Fatalf("%v %v", err, f.cfg.AlertWebhooks)
	}
	if err := run("bogus"); !errors.Is(err, errUsage) {
		t.Fatalf("%v", err)
	}
}
