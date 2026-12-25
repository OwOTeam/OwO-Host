package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"owohost/internal/ctl"
	"owohost/internal/update"
)

type fakeSvc struct {
	cfg          ctl.Config
	state        ctl.State
	paths        ctl.Paths
	installed    *ctl.InstallOptions
	calls        []string
	saved        int
	failSave     error
	failRollback error
	name         string
	vmUser       string   // what an earlier Linux installation was given
	vmDirs       []string // likewise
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
func (f *fakeSvc) RestartRunning() error {
	f.calls = append(f.calls, "restart running")
	return nil
}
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
func (f *fakeSvc) Upgrade(b string) error                  { f.calls = append(f.calls, "upgrade "+b); return nil }
func (f *fakeSvc) Rollback() error                         { f.calls = append(f.calls, "rollback"); return f.failRollback }
func (f *fakeSvc) Migrate(string, io.Writer) (bool, error) { return false, nil }

func (f *fakeSvc) VMUser() string   { return f.vmUser }
func (f *fakeSvc) VMDirs() []string { return f.vmDirs }
func (f *fakeSvc) VMRestCommand() ([]string, []string, error) {
	return []string{"runuser", "-u", "vmadmin", "--", "vmrest"}, nil, nil
}
func (f *fakeSvc) RestartVMRest() error { f.calls = append(f.calls, "restart vmrest"); return nil }

func newApp(t *testing.T, state ctl.State) (*app, *fakeSvc, *bytes.Buffer) {
	t.Helper()
	cfg := ctl.DefaultConfig()
	cfg.Source, cfg.Endpoint, cfg.Listen = "vmware", "http://127.0.0.1:8697", "127.0.0.1"
	data := t.TempDir()
	f := &fakeSvc{cfg: cfg, state: state, paths: ctl.Paths{Binary: filepath.Join(data, "owohost"), Data: data, Config: filepath.Join(data, "cfg")}}
	var out bytes.Buffer
	return &app{
		svc: f, in: strings.NewReader(""), out: &out, errOut: &out,
		probes: ctl.Probes{
			Health:      func(string) ctl.Health { return ctl.Health{OK: true} },
			Dial:        func(string) error { return nil },
			Stat:        func(string) error { return nil },
			Version:     func(string) (string, error) { return "owohost v1.2.3", nil },
			VMRest:      func(string, string, string, string) (string, string) { return "", "" },
			Workstation: func() bool { return true },
		},
		readSecret: func(string) (string, error) { return "", errors.New("no terminal in tests") },
	}, f, &out
}

// secrets answers password prompts in order.
func secrets(answers ...string) func(string) (string, error) {
	return func(string) (string, error) {
		if len(answers) == 0 {
			return "", io.EOF
		}
		next := answers[0]
		answers = answers[1:]
		return next, nil
	}
}

func TestStatusReportsStateAndAnswer(t *testing.T) {
	a, _, out := newApp(t, ctl.State{Installed: true, Enabled: true, Running: true, PID: 99})
	if err := a.run(context.Background(), []string{"status"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"运行中（进程 99）", "自启      是", "owohost v1.2.3", "http://127.0.0.1:8780", "面板响应  正常"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	a, _, out = newApp(t, ctl.State{})
	a.run(context.Background(), []string{"status"})
	if !strings.Contains(out.String(), "未安装") || !strings.Contains(out.String(), "owohostctl install") {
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
	if err := run("set", "listen", "192.168.1.10"); err != nil {
		t.Error(err)
	}
	out.Reset()
	f.state.Running = true
	run("set", "port", "9002")
	if !strings.Contains(out.String(), "owohostctl restart") {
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
	binary := filepath.Join(t.TempDir(), "owohost")
	os.WriteFile(binary, []byte("x"), 0o755)
	t.Setenv("OWOHOST_VMREST_USER", "api")
	t.Setenv("OWOHOST_VMREST_PASSWORD", "pw")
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
	f.failRollback = update.ErrNoPrevious
	if err := a.run(ctx, []string{"rollback"}); err == nil || err.Error() != "没有可以回退的旧版本" {
		t.Fatalf("it says why in words: %v", err)
	}
	a.run(ctx, []string{"logs", "-n", "300"})
	if !strings.Contains(out.String(), "log lines: 3") {
		t.Errorf("%s", out)
	}
	if err := a.run(ctx, []string{"explode"}); !errors.Is(err, errUsage) {
		t.Fatalf("%v", err)
	}
	out.Reset()
	a.run(ctx, []string{"url"})
	if !strings.HasPrefix(out.String(), "http://127.0.0.1:8780\n登录入口在面板第一次启动时生成") {
		t.Errorf("before the panel made an entry: %q", out)
	}
	out.Reset()
	a.run(ctx, nil)
	if !strings.Contains(out.String(), "owohostctl install") {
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
	if !strings.Contains(out.String(), "开机自启：是") {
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
	b.run(ctx, []string{"install", "-no-start", "-binary", "x", "-source", "vmware", "-autostart=false"})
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

type fakeUpdater struct {
	status     update.Status
	checkErr   error
	installErr error
	replaced   bool
	installed  []string
}

func (f *fakeUpdater) Check(context.Context) error { return f.checkErr }
func (f *fakeUpdater) Status() update.Status       { return f.status }
func (f *fakeUpdater) Install(_ context.Context, tag string) (bool, error) {
	f.installed = append(f.installed, tag)
	return f.replaced, f.installErr
}

func newUpdateApp(t *testing.T, state ctl.State, fu *fakeUpdater) (*app, *fakeSvc, *bytes.Buffer) {
	t.Helper()
	a, f, out := newApp(t, state)
	a.updater = fu
	f.paths.Binary = filepath.Join(t.TempDir(), "owohost")
	return a, f, out
}

func available(tag string) update.Status {
	return update.Status{Available: true, Latest: &update.Info{Tag: tag, Notes: "### 修复\n- 修了一个问题", Published: time.Now()}}
}

func TestUpdateInstallsAfterShowingTheNotesAndRestarts(t *testing.T) {
	fu := &fakeUpdater{status: available("v1.1.0"), replaced: true}
	a, f, out := newUpdateApp(t, ctl.State{Installed: true, Running: true}, fu)
	if err := a.run(context.Background(), []string{"update", "-yes"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(fu.installed) != 1 || fu.installed[0] != "v1.1.0" || strings.Join(f.calls, ",") != "restart running" {
		t.Fatalf("%v %v", fu.installed, f.calls)
	}
	for _, want := range []string{"当前版本：v1.2.3", "最新版本：v1.1.0", "修了一个问题", ".previous"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestUpdateAsksFirstAndSaysWhatWentWrong(t *testing.T) {
	// A script must not update without -yes.
	fu := &fakeUpdater{status: available("v1.1.0"), replaced: true}
	a, _, _ := newUpdateApp(t, ctl.State{Installed: true}, fu)
	if err := a.run(context.Background(), []string{"update"}); err == nil || len(fu.installed) != 0 {
		t.Fatalf("%v %v", err, fu.installed)
	}
	// Answering no in a terminal changes nothing either.
	a.interactive = true
	a.in = strings.NewReader("n\n")
	if err := a.run(context.Background(), []string{"update"}); err == nil || len(fu.installed) != 0 {
		t.Fatalf("%v %v", err, fu.installed)
	}

	for code, want := range map[error]string{
		update.ErrBadSignature: "签名不符",
		update.ErrHashMismatch: "哈希",
		update.ErrNotNewer:     "不是比当前更新",
		update.ErrOffline:      "无法连接 GitHub",
	} {
		fu := &fakeUpdater{status: available("v1.1.0"), installErr: code}
		a, f, out := newUpdateApp(t, ctl.State{Installed: true, Running: true}, fu)
		err := a.run(context.Background(), []string{"update", "-yes"})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", code, err)
		}
		if len(f.calls) != 0 {
			t.Errorf("a failed update must not restart the panel: %v\n%s", f.calls, out)
		}
	}
	fu = &fakeUpdater{checkErr: update.ErrRateLimited}
	a, _, _ = newUpdateApp(t, ctl.State{Installed: true}, fu)
	if err := a.run(context.Background(), []string{"update", "-yes"}); err == nil || !strings.Contains(err.Error(), "限制") {
		t.Errorf("%v", err)
	}
}

func TestUpdateStatesThatNeedNoDownload(t *testing.T) {
	fu := &fakeUpdater{status: update.Status{Available: false, Latest: &update.Info{Tag: "v1.2.3"}}}
	a, _, out := newUpdateApp(t, ctl.State{Installed: true}, fu)
	if err := a.run(context.Background(), []string{"update"}); err != nil || !strings.Contains(out.String(), "已是最新版本") {
		t.Fatalf("%v\n%s", err, out)
	}
	for blocked, want := range map[string]string{"noKey": "公钥", "noSignature": "签名文件", "dev": "开发版"} {
		st := available("v1.3.0")
		st.Blocked = blocked
		fu := &fakeUpdater{status: st}
		a, _, _ := newUpdateApp(t, ctl.State{Installed: true}, fu)
		if err := a.run(context.Background(), []string{"update", "-yes"}); err == nil || !strings.Contains(err.Error(), want) || len(fu.installed) != 0 {
			t.Errorf("%s: %v %v", blocked, err, fu.installed)
		}
	}
}

func TestUpdateWithoutWriteAccessSaysSudoBeforeDownloading(t *testing.T) {
	fu := &fakeUpdater{status: available("v1.1.0")}
	a, f, _ := newUpdateApp(t, ctl.State{Installed: true}, fu)
	f.paths.Binary = filepath.Join(t.TempDir(), "no", "such", "dir", "owohost")
	err := a.run(context.Background(), []string{"update", "-yes"})
	if err == nil || !strings.Contains(err.Error(), "sudo owohostctl update") || len(fu.installed) != 0 {
		t.Fatalf("%v %v", err, fu.installed)
	}
}

type fakeLinux struct {
	*fakeSvc
	on bool
}

func (f *fakeLinux) SetAutoApply(on bool) error { f.on = on; return nil }
func (f *fakeLinux) AutoApplyEnabled() bool     { return f.on }

func TestAutoApplyCommand(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true})
	linux := &fakeLinux{fakeSvc: f}
	a.svc = linux
	ctx := context.Background()
	if err := a.run(ctx, []string{"autoapply", "on"}); err != nil || !linux.on || !strings.Contains(out.String(), "不再需要密码") {
		t.Fatalf("%v\n%s", err, out)
	}
	out.Reset()
	a.run(ctx, []string{"autoapply", "status"})
	if !strings.Contains(out.String(), "开启") {
		t.Fatalf("%s", out)
	}
	out.Reset()
	if err := a.run(ctx, []string{"autoapply", "off"}); err != nil || linux.on || !strings.Contains(out.String(), "sudo") {
		t.Fatalf("%v\n%s", err, out)
	}
	if err := a.run(ctx, []string{"autoapply", "maybe"}); !errors.Is(err, errUsage) {
		t.Fatalf("%v", err)
	}
	// A service without the root helper (Windows) says so instead of pretending.
	a.svc = f
	if err := a.run(ctx, []string{"autoapply", "on"}); err == nil || !strings.Contains(err.Error(), "Windows") {
		t.Fatalf("%v", err)
	}
}

// listService remembers the services the panel may control.
type listService struct {
	ctl.Service
	names []string
}

func (l *listService) AllowedServices() ([]string, error) { return slices.Clone(l.names), nil }
func (l *listService) SetAllowedServices(names []string) error {
	l.names = names
	return nil
}

func TestServicesList(t *testing.T) {
	var out strings.Builder
	s := &listService{}
	a := &app{svc: s, out: &out}
	for _, args := range [][]string{{"add", "nginx"}, {"add", "owohost-guests"}, {"add", "-x"}, {"rm", "ssh"}, {"list"}, {"add"}} {
		if err := a.services(args); err != nil {
			fmt.Fprintln(&out, "refused", args)
		}
	}
	if len(s.names) != 1 || !strings.HasPrefix(s.names[0], "nginx") || strings.Count(out.String(), "refused") != 4 {
		t.Fatalf("%v\n%s", s.names, out.String())
	}
	if err := a.services([]string{"rm", "nginx"}); err != nil || len(s.names) != 0 {
		t.Fatalf("%v %v", err, s.names)
	}
}

func TestConfigSetsTheVMRestAccountAndPasswordTogether(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true})
	run := func(args ...string) error {
		return a.run(context.Background(), append([]string{"config", "set"}, args...))
	}
	if err := run("vmrest-user", "api"); err == nil || !strings.Contains(err.Error(), "vmrest-setup") || f.saved != 0 {
		t.Fatalf("without a terminal, half an account must be refused with a way forward: %v", err)
	}
	a.interactive = true
	a.readSecret = secrets("Good-pw1")
	if err := run("vmrest-user", "api"); err != nil || f.cfg.VMRestUser != "api" || f.cfg.VMRestPassword != "Good-pw1" {
		t.Fatalf("setting the account must ask for its password: %v %+v", err, f.cfg)
	}
	a.readSecret = secrets("")
	if err := run("vmrest-user", "ops"); err != nil || f.cfg.VMRestPassword != "Good-pw1" {
		t.Fatalf("an empty answer keeps the password: %v %+v", err, f.cfg)
	}
	f.cfg.VMRestUser, f.cfg.VMRestPassword = "", ""
	a.in = strings.NewReader("api\n")
	a.readSecret = secrets("Other-pw2")
	if err := run("vmrest-password"); err != nil || f.cfg.VMRestUser != "api" || f.cfg.VMRestPassword != "Other-pw2" {
		t.Fatalf("setting the password must ask for the account: %v %+v", err, f.cfg)
	}
	if err := run("vmrest-user", ""); err != nil || f.cfg.VMRestPassword != "" {
		t.Fatalf("clearing the account clears its password: %v %+v", err, f.cfg)
	}
	if strings.Contains(out.String(), "Other-pw2") {
		t.Error("a password must never be printed")
	}
}

func TestStatusSaysWhyTheAddressIsMissing(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true, Running: true})
	a.svc = &unreadable{f}
	if err := a.run(context.Background(), []string{"status"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "sudo") {
		t.Errorf("status must say the config could not be read:\n%s", out)
	}
	if err := a.run(context.Background(), []string{"doctor"}); err == nil || !strings.Contains(err.Error(), "sudo") {
		t.Errorf("doctor must not check a default config it made up: %v", err)
	}
}

// unreadable is an installation whose config only root may read.
type unreadable struct{ *fakeSvc }

func (u *unreadable) Load() (ctl.Config, error) {
	return ctl.Config{}, fmt.Errorf("没有权限读取 /etc/owohost/env，请用 sudo 运行：%w", os.ErrPermission)
}

func TestVMRestSetupCreatesTheAccountAndGivesItToThePanel(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true, Running: true})
	if err := a.run(context.Background(), []string{"vmrest-setup"}); err == nil {
		t.Fatal("without a terminal there is no one to ask")
	}
	a.interactive = true
	a.in = strings.NewReader("api\napi\n")
	a.readSecret = secrets("short", "short", "Good-pw1", "Good-pw1")
	var created []string
	a.createVMRestAccount = func(_ context.Context, command, _ []string, user, password string) error {
		created = append(append(created, command...), user, password)
		return nil
	}
	if err := a.run(context.Background(), []string{"vmrest-setup"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Join(created, " ") != "runuser -u vmadmin -- vmrest api Good-pw1" {
		t.Errorf("vmrest must get the account as the VM owner: %q", created)
	}
	if f.cfg.VMRestUser != "api" || f.cfg.VMRestPassword != "Good-pw1" || !slices.Contains(f.calls, "restart vmrest") {
		t.Errorf("the panel must get the same account and both restart: %+v %v", f.cfg, f.calls)
	}
	if !strings.Contains(out.String(), "不符合") || strings.Contains(out.String(), "Good-pw1") {
		t.Errorf("a weak password is explained, no password is printed:\n%s", out)
	}

	a.in = strings.NewReader("api\n")
	a.readSecret = secrets("Good-pw1", "Good-pw1")
	a.createVMRestAccount = func(context.Context, []string, []string, string, string) error { return errors.New("vmrest ended") }
	f.cfg.VMRestPassword = "Kept-pw1"
	if err := a.run(context.Background(), []string{"vmrest-setup"}); err == nil || f.cfg.VMRestPassword != "Kept-pw1" {
		t.Errorf("when vmrest refuses, the panel keeps its account: %v %+v", err, f.cfg)
	}
}

func TestDoctorRepairsWhatItCanAndChecksAgain(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true, Enabled: true})
	f.cfg.Protect = []string{"prod"}
	a.probes.Health = func(string) ctl.Health { return ctl.Health{OK: f.state.Running} }
	a.interactive = true
	a.in = strings.NewReader("y\n")
	if err := a.run(context.Background(), []string{"doctor"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !slices.Contains(f.calls, "start") || !strings.Contains(out.String(), "再体检一次") {
		t.Errorf("a stopped panel must be started and checked again: %v\n%s", f.calls, out)
	}

	// Declining leaves things as they are and still reports the failure.
	a, f, out = newApp(t, ctl.State{Installed: true, Enabled: true})
	a.interactive = true
	a.in = strings.NewReader("n\nn\n")
	if err := a.run(context.Background(), []string{"doctor"}); err == nil || slices.Contains(f.calls, "start") {
		t.Errorf("%v %v\n%s", err, f.calls, out)
	}
}

func TestInstallKeepsTheEarlierVMOwnerAndDirectories(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the VM owner and directories are Linux options")
	}
	a, f, _ := newApp(t, ctl.State{Installed: true})
	f.vmUser, f.vmDirs = "vmadmin", []string{"/srv/vms"}
	t.Setenv("SUDO_USER", "someone")
	a.run(context.Background(), []string{"install", "-no-start", "-binary", "x"})
	if f.installed.VMUser != "vmadmin" || !slices.Equal(f.installed.VMDirs, []string{"/srv/vms"}) {
		t.Fatalf("%+v", f.installed)
	}
	a.run(context.Background(), []string{"install", "-no-start", "-binary", "x", "-vm-user", "other", "-vm-dir", "/vm2"})
	if f.installed.VMUser != "other" || !slices.Equal(f.installed.VMDirs, []string{"/vm2"}) {
		t.Fatalf("given options win: %+v", f.installed)
	}
}

func TestDoctorWaitsForVMRestToStartBeforeCallingItDown(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true, Enabled: true, Running: true})
	os.WriteFile(filepath.Join(f.paths.Data, "password"), []byte("hash"), 0o600)
	f.cfg.Protect = []string{"prod"}
	answers := []string{"offline", "offline", ""}
	a.probes.VMRest = func(string, string, string, string) (string, string) {
		status := answers[0]
		if len(answers) > 1 {
			answers = answers[1:]
		}
		return status, "no such file or directory"
	}
	a.interactive = true
	if err := a.run(context.Background(), []string{"doctor"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if slices.Contains(f.calls, "restart vmrest") || strings.Contains(out.String(), "[失败]") {
		t.Errorf("a vmrest that is still starting must not be reported or restarted:\n%s", out)
	}
}

func TestEntryShowsAndChangesTheLoginAddress(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true, Running: true})
	ctx := context.Background()
	if err := a.run(ctx, []string{"entry", "set", "door-2026"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.calls, "restart") || !strings.Contains(out.String(), "http://127.0.0.1:8780/door-2026") || !strings.Contains(out.String(), "重新登录") {
		t.Fatalf("%v\n%s", f.calls, out)
	}
	out.Reset()
	if err := a.run(ctx, []string{"url"}); err != nil || strings.TrimSpace(out.String()) != "http://127.0.0.1:8780/door-2026" {
		t.Fatalf("%v %q", err, out)
	}
	out.Reset()
	a.run(ctx, []string{"entry", "reset"})
	if strings.Contains(out.String(), "door-2026") || !strings.Contains(out.String(), "http://127.0.0.1:8780/") {
		t.Fatalf("%s", out)
	}
	for _, bad := range [][]string{{"entry", "set", "api"}, {"entry", "set", "a b c d e"}, {"entry", "set"}} {
		if err := a.run(ctx, bad); err == nil {
			t.Errorf("%v must be refused", bad)
		}
	}
}
