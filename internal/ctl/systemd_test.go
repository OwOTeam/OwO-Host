package ctl

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"owohost/deploy"
)

// recorder is a Runner that remembers every command and answers from a table.
type recorder struct {
	calls   []string
	answers map[string]string
	fail    map[string]bool
}

func (r *recorder) Output(name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, line)
	if r.fail[line] {
		return "denied", errors.New("exit status 1")
	}
	return r.answers[line], nil
}

func (r *recorder) Attach(_ io.Reader, _, _ io.Writer, name string, args ...string) error {
	_, err := r.Output(name, args...)
	return err
}

func (r *recorder) ran(prefix string) bool {
	for _, c := range r.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func newSystemd(t *testing.T, euid int) (*systemd, *recorder) {
	t.Helper()
	rec := &recorder{answers: map[string]string{}, fail: map[string]bool{}}
	return &systemd{run: rec, root: t.TempDir(), euid: func() int { return euid }}, rec
}

func writeUnit(t *testing.T, s *systemd) {
	t.Helper()
	unit := s.path("/etc/systemd/system/owohost.service")
	os.MkdirAll(filepath.Dir(unit), 0o755)
	os.WriteFile(unit, []byte("[Service]\nUser=vmadmin\nExecStart=/usr/local/bin/owohost\n"), 0o644)
}

func TestSystemdConfigRoundTripKeepsTheRestOfTheFile(t *testing.T) {
	s, _ := newSystemd(t, 0)
	env := s.Paths().Config
	os.MkdirAll(filepath.Dir(env), 0o700)
	os.WriteFile(env, []byte("# vmrest account created with: vmrest -C\nOWOHOST_VMREST_USER=\nOWOHOST_VMREST_PASSWORD=\nOWOHOST_ENDPOINT=unix:///tmp/vmware-me/vmrest.sock\nOWOHOST_LISTEN=127.0.0.1\nOWOHOST_ARGS=\nCUSTOM=keep\n"), 0o600)

	c, err := s.Load()
	if err != nil || c.Source != "vmware" || c.Listen != "127.0.0.1" || c.Port != 8780 || c.Endpoint != "unix:///tmp/vmware-me/vmrest.sock" {
		t.Fatalf("%+v %v", c, err)
	}
	c.Listen, c.Port = "192.168.1.10", 9000
	c.Protect = []string{"Production VM"}
	c.Hosts = []string{"vmhost.lan"}
	c.VMRestUser, c.VMRestPassword = "api", "s3cret"
	if err := s.Save(c); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(env)
	for _, want := range []string{"# vmrest account", "CUSTOM=keep", "OWOHOST_LISTEN=192.168.1.10", "OWOHOST_VMREST_USER=api",
		`OWOHOST_ARGS=-port 9000 -protect "Production VM" -host vmhost.lan`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %q in\n%s", want, raw)
		}
	}
	back, err := s.Load()
	if err != nil || back.Port != 9000 || !reflect.DeepEqual(back.Protect, c.Protect) || back.VMRestPassword != "s3cret" {
		t.Fatalf("%+v %v", back, err)
	}
	if info, _ := os.Stat(env); os.PathSeparator == '/' && info.Mode().Perm() != 0o600 {
		t.Errorf("the file holds a password: mode %v", info.Mode())
	}
	bad := back
	bad.Listen = "0.0.0.0"
	if s.Save(bad) == nil {
		t.Error("an invalid config must not be written")
	}
}

func TestSystemdStatesAndActions(t *testing.T) {
	s, rec := newSystemd(t, 0)
	if st, _ := s.State(); st.Installed {
		t.Fatal("no unit file means not installed")
	}
	writeUnit(t, s)
	rec.answers["systemctl is-active owohost"] = "active"
	rec.answers["systemctl is-enabled owohost"] = "enabled"
	rec.answers["systemctl show owohost -p MainPID --value"] = "4242"
	st, _ := s.State()
	if !st.Installed || !st.Running || !st.Enabled || st.PID != 4242 {
		t.Fatalf("%+v", st)
	}
	for verb, fn := range map[string]func() error{"start": s.Start, "stop": s.Stop, "restart": s.Restart} {
		if err := fn(); err != nil || !rec.ran("systemctl "+verb+" owohost") {
			t.Errorf("%s: %v %v", verb, err, rec.calls)
		}
	}
	// Stopping the panel must not touch the shutdown hook or vmrest.
	for _, c := range rec.calls {
		if strings.Contains(c, "owohost-guests") || strings.Contains(c, "owohost-vmrest") {
			t.Errorf("stop/start must leave other services alone: %s", c)
		}
	}
	rec.fail["systemctl start owohost"] = true
	if err := s.Start(); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Errorf("the reason must reach the user: %v", err)
	}
	if got := s.VMUser(); got != "vmadmin" {
		t.Errorf("unit user %q", got)
	}
}

func TestSystemdInstallRunsTheEmbeddedScriptAndWritesTheConfig(t *testing.T) {
	s, rec := newSystemd(t, 0)
	binary := filepath.Join(t.TempDir(), "owohost")
	os.WriteFile(binary, []byte("x"), 0o755)
	c := DefaultConfig()
	c.Source, c.Protect = "vmware", []string{"prod"}
	if err := s.Install(InstallOptions{Config: c, Binary: binary, VMUser: "vmadmin", VMDirs: []string{"/vm", "/vm2"}}); err != nil {
		t.Fatal(err)
	}
	var bash string
	for _, call := range rec.calls {
		if strings.HasPrefix(call, "bash ") {
			bash = call
		}
	}
	if !strings.Contains(bash, "install.sh "+binary+" vmadmin /vm /vm2") {
		t.Fatalf("calls: %v", rec.calls)
	}
	got, err := s.Load()
	if err != nil || got.Endpoint != "unix:///tmp/vmware-vmadmin/vmrest.sock" || !reflect.DeepEqual(got.Protect, []string{"prod"}) {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestSystemdInstallRefusesWhatCannotWork(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "owohost")
	os.WriteFile(binary, []byte("x"), 0o755)
	vmware := DefaultConfig()
	vmware.Source = "vmware"
	cases := map[string]struct {
		euid int
		opt  InstallOptions
	}{
		"not root":       {1000, InstallOptions{Config: vmware, Binary: binary, VMUser: "u", VMDirs: []string{"/vm"}}},
		"mock source":    {0, InstallOptions{Config: DefaultConfig(), Binary: binary, VMUser: "u", VMDirs: []string{"/vm"}}},
		"no user":        {0, InstallOptions{Config: vmware, Binary: binary, VMDirs: []string{"/vm"}}},
		"no directory":   {0, InstallOptions{Config: vmware, Binary: binary, VMUser: "u"}},
		"missing binary": {0, InstallOptions{Config: vmware, Binary: "/no/such", VMUser: "u", VMDirs: []string{"/vm"}}},
	}
	for name, c := range cases {
		s, rec := newSystemd(t, c.euid)
		if err := s.Install(c.opt); err == nil {
			t.Errorf("%s must be refused", name)
		}
		if rec.ran("bash") {
			t.Errorf("%s: nothing may run before the checks pass", name)
		}
	}
}

func TestSystemdUninstallNeverStopsTheShutdownHook(t *testing.T) {
	s, rec := newSystemd(t, 0)
	writeUnit(t, s)
	os.MkdirAll(s.path("/usr/local/bin"), 0o755)
	os.WriteFile(s.path("/usr/local/bin/owohost"), nil, 0o755)
	os.WriteFile(s.path("/usr/local/bin/owohostctl"), nil, 0o755)
	os.MkdirAll(s.path("/var/lib/owohost"), 0o700)
	os.WriteFile(s.path("/var/lib/owohost/password"), []byte("hash"), 0o600)
	if err := s.Uninstall(false); err != nil {
		t.Fatal(err)
	}
	for _, c := range rec.calls {
		if strings.Contains(c, "owohost-guests") && (strings.Contains(c, "stop") || strings.Contains(c, "--now")) {
			t.Fatalf("stopping owohost-guests would shut down every running VM: %s", c)
		}
	}
	if _, err := os.Stat(s.path("/etc/systemd/system/owohost.service")); err == nil {
		t.Error("the unit file must be removed")
	}
	if _, err := os.Stat(s.path("/var/lib/owohost/password")); err != nil {
		t.Error("data is kept unless purge is asked for")
	}
	if _, err := os.Stat(s.path("/usr/local/bin/owohostctl")); err == nil {
		t.Error("the tool install put on the PATH must go too")
	}
	if err := s.Uninstall(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path("/var/lib/owohost")); err == nil {
		t.Error("purge removes the data")
	}
	if err := (&systemd{run: rec, root: t.TempDir(), euid: func() int { return 1 }}).Uninstall(false); err == nil {
		t.Error("uninstall needs root")
	}
}

func TestReplaceProgramKeepsThePreviousOne(t *testing.T) {
	dir := t.TempDir()
	current, next := filepath.Join(dir, "owohost"), filepath.Join(dir, "next")
	os.WriteFile(current, []byte("old"), 0o755)
	os.WriteFile(next, []byte("new"), 0o755)
	if err := replaceProgram(current, next); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(current); string(got) != "new" {
		t.Fatalf("%s", got)
	}
	if prev, _ := os.ReadFile(current + ".previous"); string(prev) != "old" {
		t.Fatalf("%s", prev)
	}
	if _, err := os.Stat(current + ".new"); err == nil {
		t.Fatal("no staging file may remain")
	}
	if err := replaceProgram(current, filepath.Join(dir, "missing")); err == nil {
		t.Fatal("a missing source must fail")
	}
	if got, _ := os.ReadFile(current); string(got) != "new" {
		t.Fatal("a failed upgrade must leave the program as it was")
	}
}

func TestSystemdAutostartTouchesOnlyThePanelAndVMRest(t *testing.T) {
	s, rec := newSystemd(t, 0)
	if err := s.SetAutostart(true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAutostart(false); err != nil {
		t.Fatal(err)
	}
	if strings.Join(rec.calls, "|") != "systemctl enable owohost owohost-vmrest|systemctl disable owohost owohost-vmrest" {
		t.Fatalf("%v", rec.calls)
	}
	for _, c := range rec.calls {
		if strings.Contains(c, "owohost-guests") {
			t.Fatalf("the shutdown hook must keep working either way: %s", c)
		}
	}
	rec.fail["systemctl enable owohost owohost-vmrest"] = true
	if err := s.SetAutostart(true); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("the reason must reach the user: %v", err)
	}
	if err := (&systemd{run: rec, root: t.TempDir(), euid: func() int { return 1000 }}).SetAutostart(true); err == nil {
		t.Fatal("changing boot services needs root")
	}
	// Installing with autostart off disables right after the script.
	s2, rec2 := newSystemd(t, 0)
	binary := filepath.Join(t.TempDir(), "owohost")
	os.WriteFile(binary, []byte("x"), 0o755)
	c := DefaultConfig()
	c.Source = "vmware"
	if err := s2.Install(InstallOptions{Config: c, Binary: binary, VMUser: "u", VMDirs: []string{"/vm"}, NoAutostart: true}); err != nil {
		t.Fatal(err)
	}
	if !rec2.ran("systemctl disable owohost owohost-vmrest") {
		t.Fatalf("%v", rec2.calls)
	}
}

func TestSystemdKeepsAlertWebhooksInTheEnvironmentFile(t *testing.T) {
	s, _ := newSystemd(t, 0)
	env := s.Paths().Config
	os.MkdirAll(filepath.Dir(env), 0o700)
	os.WriteFile(env, []byte("OWOHOST_ENDPOINT=unix:///tmp/vmware-me/vmrest.sock\nOWOHOST_LISTEN=127.0.0.1\nOWOHOST_ARGS=\n"), 0o600)
	c, _ := s.Load()
	if len(c.AlertWebhooks) != 0 {
		t.Fatalf("%v", c.AlertWebhooks)
	}
	c.AlertWebhooks = []string{"wecom=https://qyapi.example/send?key=k", "text=http://192.168.0.5:8080/owohost"}
	if err := s.Save(c); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(env)
	if !strings.Contains(string(raw), "OWOHOST_ALERT_WEBHOOKS=wecom=https://qyapi.example/send?key=k text=http://192.168.0.5:8080/owohost") {
		t.Fatalf("%s", raw)
	}
	if strings.Contains(ParseEnv(string(raw)).Get("OWOHOST_ARGS"), "qyapi") {
		t.Fatal("the addresses belong in their own variable, not in the arguments")
	}
	back, _ := s.Load()
	if !reflect.DeepEqual(back.AlertWebhooks, c.AlertWebhooks) {
		t.Fatalf("%v", back.AlertWebhooks)
	}
}

func TestSystemdAutoApplyInstallsAndRemovesTheUpdateUnits(t *testing.T) {
	s, rec := newSystemd(t, 0)
	rec.answers["systemctl is-enabled owohost-update.path"] = "disabled"
	if s.AutoApplyEnabled() {
		t.Fatal("disabled")
	}
	if err := s.SetAutoApply(true); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"owohost-update.path", "owohost-update.service"} {
		if raw, err := os.ReadFile(s.path("/etc/systemd/system/" + name)); err != nil || len(raw) == 0 {
			t.Fatalf("%s was not written: %v", name, err)
		}
	}
	if !rec.ran("systemctl daemon-reload") || !rec.ran("systemctl enable --now owohost-update.path") {
		t.Fatalf("%v", rec.calls)
	}
	rec.answers["systemctl is-enabled owohost-update.path"] = "enabled"
	if !s.AutoApplyEnabled() {
		t.Fatal("enabled")
	}
	if err := s.SetAutoApply(false); err != nil || !rec.ran("systemctl disable --now owohost-update.path") {
		t.Fatalf("%v %v", err, rec.calls)
	}
	if err := (&systemd{run: rec, root: t.TempDir(), euid: func() int { return 1000 }}).SetAutoApply(true); err == nil {
		t.Fatal("installing a root service needs root")
	}
	rec.fail["systemctl enable --now owohost-update.path"] = true
	if err := s.SetAutoApply(true); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("%v", err)
	}
}

// The helper runs as root on a directory the panel's user can write to, so the unit files are
// part of the security design and must not drift.
func TestUpdateUnitsKeepTheirSafeguards(t *testing.T) {
	path, _ := deploy.Linux.ReadFile("linux/owohost-update.path")
	service, _ := deploy.Linux.ReadFile("linux/owohost-update.service")
	for _, want := range []string{"PathExists=/var/lib/owohost/update/pending/release.json", "Unit=owohost-update.service", "WantedBy=multi-user.target"} {
		if !strings.Contains(string(path), want) {
			t.Errorf("path unit lacks %s", want)
		}
	}
	for _, want := range []string{
		"ExecStart=/usr/local/bin/owohost apply-update -auto -data /var/lib/owohost",
		"ExecStartPost=/usr/bin/systemctl --no-block restart owohost.service",
		"NoNewPrivileges=yes", "ProtectSystem=full", "ProtectHome=yes", "PrivateTmp=yes",
		"RuntimeDirectory=owohost-update", "ReadWritePaths=/usr/local/bin /var/lib/owohost",
		"ConditionPathExists=/var/lib/owohost/update/pending/release.json", "Type=oneshot",
	} {
		if !strings.Contains(string(service), want) {
			t.Errorf("service unit lacks %s", want)
		}
	}
	script, _ := deploy.Linux.ReadFile("linux/install.sh")
	for _, want := range []string{"owohost-update.path", "owohost-update.service", "systemctl enable --now owohost-update.path", "/usr/local/bin/owohostctl"} {
		if !strings.Contains(string(script), want) {
			t.Errorf("install.sh lacks %s", want)
		}
	}
}

func TestVMRestServiceRestartsEvenAfterACleanExit(t *testing.T) {
	unit, _ := deploy.Linux.ReadFile("linux/owohost-vmrest.service")
	if !strings.Contains(string(unit), "\nRestart=always\n") {
		t.Fatal("vmrest exits with status 0 on SIGTERM; on-failure would leave it down and the panel blind")
	}
	if !strings.Contains(string(unit), "KillMode=process") {
		t.Fatal("virtual machines started through vmrest must survive its restart")
	}
}

// The helper runs as root, so the unit must name the panel's user as the only one it serves.
func TestSystemdAdminWritesTheUnitForThePanelUser(t *testing.T) {
	s, rec := newSystemd(t, 0)
	if err := s.SetAdmin(true); err == nil {
		t.Fatal("without the panel's unit there is no user to allow")
	}
	writeUnit(t, s)
	if err := s.SetAdmin(true); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.path("/etc/systemd/system/owohost-admin.service"))
	if err != nil || !strings.Contains(string(raw), "admin-agent -user vmadmin -access full -panel-port 8780 ") || strings.Contains(string(raw), "@") {
		t.Fatalf("%v %s", err, raw)
	}
	if !rec.ran("systemctl enable owohost-admin") || !rec.ran("systemctl restart owohost-admin") {
		t.Fatalf("%v", rec.calls)
	}
	// Off keeps the helper for sign-in: it only stops offering the host access pages.
	if err := s.SetAdmin(false); err != nil || rec.ran("systemctl disable --now owohost-admin") {
		t.Fatalf("%v %v", err, rec.calls)
	}
	raw, _ = os.ReadFile(s.path("/etc/systemd/system/owohost-admin.service"))
	if !strings.Contains(string(raw), "-access auth ") {
		t.Fatalf("%s", raw)
	}
	if err := (&systemd{run: rec, root: t.TempDir(), euid: func() int { return 1000 }}).SetAdmin(true); err == nil {
		t.Fatal("needs root")
	}
}

func TestSystemdSaysWhenItNeedsRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read anything")
	}
	s, _ := newSystemd(t, 1000)
	env := s.Paths().Config
	os.MkdirAll(filepath.Dir(env), 0o700)
	os.WriteFile(env, []byte("OWOHOST_LISTEN=auto\n"), 0o000)
	if _, err := s.Load(); !errors.Is(err, os.ErrPermission) || !strings.Contains(err.Error(), "sudo") || strings.Contains(err.Error(), "没有安装") {
		t.Errorf("an unreadable config must ask for sudo, not suggest a missing install: %v", err)
	}
	if _, _, err := s.VMRestCommand(); err == nil {
		t.Error("vmrest-setup must need root to run vmrest as another user")
	}
}

func TestSystemdRemembersTheVMDirectoriesAndRestartsVMRestWithThePanel(t *testing.T) {
	s, rec := newSystemd(t, 0)
	unit := s.path("/etc/systemd/system/owohost-guests.service")
	os.MkdirAll(filepath.Dir(unit), 0o755)
	os.WriteFile(unit, []byte("[Unit]\nRequiresMountsFor=/srv/vms /mnt/more\n"), 0o644)
	if got := s.VMDirs(); !reflect.DeepEqual(got, []string{"/srv/vms", "/mnt/more"}) {
		t.Errorf("%q", got)
	}
	if err := s.RestartVMRest(); err != nil || !rec.ran("systemctl restart owohost-vmrest owohost") {
		t.Errorf("%v %v", err, rec.calls)
	}
}

// Without VMware Workstation vmrest cannot start; the panel must not go down with it, and vmrest
// must not be restarted forever.
func TestPanelRunsWithoutVMware(t *testing.T) {
	read := func(name string) string {
		data, err := deploy.Linux.ReadFile("linux/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	panel, vmrest, stop := read("owohost.service"), read("owohost-vmrest.service"), read("stop-guests.sh")
	if strings.Contains(panel, "Requires=") || !strings.Contains(panel, "Wants=owohost-vmrest.service") {
		t.Errorf("the panel may only want vmrest:\n%s", panel)
	}
	if !strings.Contains(vmrest, "ConditionFileIsExecutable=/usr/bin/vmrest") {
		t.Errorf("vmrest must be skipped when it is not installed:\n%s", vmrest)
	}
	if !strings.Contains(stop, `[ -x "$vmrun" ] || exit 0`) {
		t.Errorf("the shutdown hook must not fail without vmrun:\n%s", stop)
	}
}
