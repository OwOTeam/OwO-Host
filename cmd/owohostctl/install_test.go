package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"owohost/internal/ctl"
	"owohost/internal/netcfg"
	"owohost/internal/vmrestaccount"
)

func TestInstallWithoutWorkstationAsksNothingAboutVMs(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the Linux questions")
	}
	t.Setenv("SUDO_USER", "")
	a, f, out := newApp(t, ctl.State{})
	a.interactive = true
	a.probes.Workstation = func() bool { return false }
	a.in = strings.NewReader("me\n")
	if err := a.run(context.Background(), []string{"install", "-binary", "x", "-no-start"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if o := f.installed; o.Config.Source != "vmware" || o.VMUser != "me" || len(o.VMDirs) != 0 || len(o.Config.Protect) != 0 {
		t.Fatalf("%+v", o)
	}
	for _, question := range []string{"虚拟机所在的目录", "需要输入名称确认才能关机", "数据来源"} {
		if strings.Contains(out.String(), question) {
			t.Errorf("must not ask %q:\n%s", question, out)
		}
	}
	if !strings.Contains(out.String(), "再运行一次 owohostctl install") || strings.Contains(out.String(), "现在启动面板") {
		t.Errorf("it says how to add Workstation, and -no-start does not ask to start:\n%s", out)
	}

	// Workstation is there now: the same command asks for what was left out.
	a.probes.Workstation = func() bool { return true }
	f.vmUser = "me"
	a.in = strings.NewReader("prod\n/srv/vms\n")
	if err := a.run(context.Background(), []string{"install", "-binary", "x", "-no-start"}); err != nil {
		t.Fatal(err)
	}
	if o := f.installed; !slices.Equal(o.VMDirs, []string{"/srv/vms"}) || !slices.Equal(o.Config.Protect, []string{"prod"}) {
		t.Fatalf("%+v\n%s", o, out)
	}
	// A source the Linux service refuses is refused before any question.
	f.installed = nil
	if err := a.run(context.Background(), []string{"install", "-binary", "x", "-source", "none"}); err == nil || f.installed != nil {
		t.Fatalf("%v", err)
	}
}

func TestReinstallSaysWhatItDidAndKeepsAutostartOff(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true, Running: true})
	ctx := context.Background()
	if err := a.run(ctx, []string{"install", "-binary", "x"}); err != nil {
		t.Fatal(err)
	}
	if !f.installed.NoAutostart || !strings.Contains(out.String(), "已连同它用到的服务") || !strings.Contains(out.String(), "开机自启保持关闭") {
		t.Fatalf("%+v\n%s", f.installed, out)
	}
	f.state = ctl.State{Installed: true}
	if err := a.run(ctx, []string{"install", "-binary", "x", "-autostart"}); err != nil || f.installed.NoAutostart {
		t.Fatalf("asking for it turns it on: %v %+v", err, f.installed)
	}
}

// noted is a service that keeps the helper's records.
type noted struct{ *fakeSvc }

func (n noted) UninstallNotes(purge bool) (before, after string) {
	if purge {
		return "deletes the key", "kept wireguard"
	}
	return "", "kept the key"
}

func TestUninstallSaysWhatHappensToTheHelpersRecords(t *testing.T) {
	a, f, out := newApp(t, ctl.State{Installed: true})
	a.svc, a.interactive = noted{f}, true
	a.in = strings.NewReader("n\n")
	if err := a.run(context.Background(), []string{"uninstall", "-purge"}); err == nil || len(f.calls) != 0 || !strings.HasPrefix(out.String(), "deletes the key\n") {
		t.Fatalf("it must be said before the question: %v %v\n%s", err, f.calls, out)
	}
	out.Reset()
	if err := a.run(context.Background(), []string{"uninstall", "-yes"}); err != nil || !strings.HasSuffix(out.String(), "kept the key\n") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestConfigSetWinsOverTheSettingsPage(t *testing.T) {
	a, f, _ := newApp(t, ctl.State{Installed: true})
	run := func(args ...string) error {
		return a.run(context.Background(), append([]string{"config", "set"}, args...))
	}
	store := netcfg.Open(f.paths.Data)
	effective := func() (string, int) { return store.Effective(f.cfg.Listen, f.cfg.Port, time.Now()) }
	pick := func(address string, port int) {
		t.Helper()
		if _, err := store.Try(address, port, f.cfg.Listen, f.cfg.Port, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	pick("192.168.1.10", 9000)
	if err := run("port", "8780"); err == nil || !strings.Contains(err.Error(), "试用") || f.saved != 0 || store.Load() == nil {
		t.Fatalf("a trial would undo the command: %v", err)
	}
	if err := run("terminal", "on"); err != nil {
		t.Fatalf("other settings are not held up by a trial: %v", err)
	}
	store.Confirm()
	// -port is 8780 already; the command must still move the panel there, and leave the address.
	if err := run("port", "8780"); err != nil {
		t.Fatal(err)
	}
	if address, port := effective(); address != "192.168.1.10" || port != 8780 {
		t.Fatalf("%s %d", address, port)
	}
	pick("192.168.1.11", 9000)
	store.Confirm()
	if err := run("listen", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if address, port := effective(); address != "127.0.0.1" || port != 9000 {
		t.Fatalf("%s %d", address, port)
	}
	// Only the port differs from the command line, and the command names the port it already has.
	f.cfg.Port = 8780
	pick("127.0.0.1", 9100)
	store.Confirm()
	if err := run("port", "8780"); err != nil {
		t.Fatal(err)
	}
	if address, port := effective(); address != "127.0.0.1" || port != 8780 {
		t.Fatalf("%s %d", address, port)
	}
	// A trial that ran out counts as what it goes back to, here nothing.
	if _, err := store.Try("192.168.1.12", 9100, f.cfg.Listen, f.cfg.Port, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := run("port", "9001"); err != nil {
		t.Fatal(err)
	}
	if address, port := effective(); address != "127.0.0.1" || port != 9001 {
		t.Fatalf("%s %d", address, port)
	}
}

func TestVMRestAccountFromTheCommandLineWinsOverTheSettingsPage(t *testing.T) {
	a, f, _ := newApp(t, ctl.State{Installed: true})
	a.interactive = true
	f.cfg.VMRestUser, f.cfg.VMRestPassword = "api", "Good-pw1"
	store := vmrestaccount.Open(f.paths.Data)
	page := func() {
		t.Helper()
		if err := store.Save("page", "Page-pw1", f.cfg.VMRestUser, f.cfg.VMRestPassword); err != nil {
			t.Fatal(err)
		}
	}
	effective := func() string {
		user, password := store.Effective(f.cfg.VMRestUser, f.cfg.VMRestPassword)
		return user + " " + password
	}
	page()
	a.in = strings.NewReader("api\n")
	a.readSecret = secrets("Good-pw1", "Good-pw1")
	a.createVMRestAccount = func(context.Context, []string, []string, string, string) error { return nil }
	if err := a.run(context.Background(), []string{"vmrest-setup"}); err != nil || effective() != "api Good-pw1" {
		t.Fatalf("typing the earlier account again must bring it back: %v %s", err, effective())
	}
	page()
	if err := a.run(context.Background(), []string{"config", "set", "vmrest-password", "New-pw12"}); err != nil || effective() != "page New-pw12" {
		t.Fatalf("the password belongs to the account in use: %v %s", err, effective())
	}
	if _, err := os.Stat(filepath.Join(f.paths.Data, "vmrest.json")); err == nil {
		t.Fatal("the page's account must be gone")
	}
}

// Nobody can answer in a script: a new installation starts, one that was stopped stays stopped.
func TestInstallInAScriptStartsANewPanel(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state ctl.State
		args  []string
		start bool
	}{
		{"new", ctl.State{}, nil, true},
		{"new with -no-start", ctl.State{}, []string{"-no-start"}, false},
		{"stopped before", ctl.State{Installed: true}, nil, false},
	} {
		a, f, out := newApp(t, tc.state)
		if err := a.run(context.Background(), append([]string{"install", "-binary", "x", "-vm-user", "me", "-vm-dir", "/vm"}, tc.args...)); err != nil {
			t.Fatalf("%s: %v\n%s", tc.name, err, out)
		}
		if started := slices.Contains(f.calls, "start"); started != tc.start {
			t.Errorf("%s: started %v\n%s", tc.name, started, out)
		}
	}
}
