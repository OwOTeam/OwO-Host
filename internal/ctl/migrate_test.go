package ctl

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// oldLinux lays out an OwO! VM installation under the test's root.
func oldLinux(t *testing.T) (*systemd, *recorder, string) {
	t.Helper()
	s, rec := newSystemd(t, 0)
	units := s.path("/etc/systemd/system")
	os.MkdirAll(units, 0o755)
	os.WriteFile(filepath.Join(units, "owovm.service"), []byte("[Service]\nUser=vmadmin\nExecStart=/usr/local/bin/owovm\n"), 0o644)
	os.WriteFile(filepath.Join(units, "owovm-guests.service"), []byte("[Unit]\nRequiresMountsFor=/vm /data/vm\n[Service]\nExecStop=/usr/local/lib/owovm/stop-guests.sh\n"), 0o644)
	for _, name := range []string{"owovm-vmrest.service", "owovm-update.path", "owovm-update.service", "owovm-admin.service"} {
		os.WriteFile(filepath.Join(units, name), []byte("[Service]\n"), 0o644)
	}
	os.MkdirAll(s.path("/etc/owovm"), 0o700)
	os.WriteFile(s.path("/etc/owovm/env"), []byte("OWOVM_ENDPOINT=unix:///tmp/vmware-vmadmin/vmrest.sock\nOWOVM_LISTEN=auto\nOWOVM_ARGS=-port 9000 -images /var/lib/owovm/iso\n"), 0o600)
	os.MkdirAll(s.path("/var/lib/owovm"), 0o700)
	os.WriteFile(s.path("/var/lib/owovm/password"), []byte("hash"), 0o600)
	os.MkdirAll(s.path("/var/lib/owovm-admin"), 0o700)
	os.MkdirAll(s.path("/usr/local/bin"), 0o755)
	os.WriteFile(s.path("/usr/local/bin/owovm"), []byte("old"), 0o755)
	os.WriteFile(s.path("/usr/local/bin/owovm.previous"), []byte("older"), 0o755)
	for _, u := range oldUnits {
		rec.answers["systemctl is-enabled "+u] = "enabled"
		rec.answers["systemctl is-active "+u] = "active"
	}
	rec.answers["systemctl is-active owovm-update.path"] = "inactive"
	pkg := t.TempDir()
	binary := filepath.Join(pkg, "owohost")
	os.WriteFile(binary, []byte("#!/bin/sh\necho owohost v1.0.0\n"), 0o755)
	os.WriteFile(filepath.Join(pkg, "owohostctl"), []byte("ctl"), 0o755)
	return s, rec, binary
}

func TestSystemdMigrateMovesEverythingAndKeepsTheMachinesRunning(t *testing.T) {
	s, rec, binary := oldLinux(t)
	migrated, err := s.Migrate(binary, io.Discard)
	if err != nil || !migrated {
		t.Fatal(migrated, err)
	}
	env, _ := os.ReadFile(s.path("/etc/owohost/env"))
	if !strings.Contains(string(env), "OWOHOST_ARGS=-port 9000 -images /var/lib/owohost/iso") || strings.Contains(string(env), "OWOVM") {
		t.Fatalf("env:\n%s", env)
	}
	if _, err := os.Stat(s.path("/var/lib/owohost/password")); err != nil {
		t.Fatal("data not moved")
	}
	unit, _ := os.ReadFile(s.path("/etc/systemd/system/owohost.service"))
	guests, _ := os.ReadFile(s.path("/etc/systemd/system/owohost-guests.service"))
	if !strings.Contains(string(unit), "User=vmadmin") || !strings.Contains(string(guests), "RequiresMountsFor=/vm /data/vm") {
		t.Fatalf("units:\n%s\n%s", unit, guests)
	}
	for _, gone := range []string{"/etc/systemd/system/owovm.service", "/etc/systemd/system/owovm-guests.service", "/etc/owovm", "/var/lib/owovm", "/usr/local/bin/owovm.previous"} {
		if _, err := os.Lstat(s.path(gone)); err == nil {
			t.Errorf("%s left behind", gone)
		}
	}
	if target, _ := os.Readlink(s.path("/usr/local/bin/owovmctl")); target != "owohostctl" {
		t.Errorf("owovmctl -> %q", target)
	}
	if got, _ := os.ReadFile(s.path("/usr/local/bin/owohostctl")); string(got) != "ctl" {
		t.Error("owohostctl not installed")
	}
	// The old shutdown hook is defused before it is stopped, so stopping it stops no machine.
	reload := slices.Index(rec.calls, "systemctl daemon-reload")
	stop := slices.Index(rec.calls, "systemctl stop owovm-guests")
	if reload < 0 || stop < reload {
		t.Fatalf("calls: %v", rec.calls)
	}
	for _, want := range []string{"systemctl enable owohost", "systemctl start owohost", "systemctl start owohost-vmrest",
		"systemctl enable owohost-update.path", "systemctl restart owohost-admin"} {
		if !slices.Contains(rec.calls, want) {
			t.Errorf("missing %q in %v", want, rec.calls)
		}
	}
	if slices.Contains(rec.calls, "systemctl start owohost-update.path") {
		t.Error("started a unit that was not running")
	}
	admin, _ := os.ReadFile(s.path("/etc/systemd/system/owohost-admin.service"))
	if !strings.Contains(string(admin), "-panel-port 9000") {
		t.Fatalf("admin unit:\n%s", admin)
	}
	if again, err := s.Migrate(binary, io.Discard); again || err != nil {
		t.Fatal("second run should find nothing", again, err)
	}
}

func TestSystemdMigrateRefusesTwoInstallations(t *testing.T) {
	s, rec, binary := oldLinux(t)
	writeUnit(t, s)
	if _, err := s.Migrate(binary, io.Discard); err == nil {
		t.Fatal("expected a conflict")
	}
	if rec.ran("systemctl stop") {
		t.Fatal("stopped something before refusing")
	}
}

func TestWindowsMigrateMovesTheFolderTaskAndService(t *testing.T) {
	f := newWin(t)
	f.w.elevated = func() bool { return true }
	f.w.programFiles, f.w.programData = t.TempDir(), t.TempDir()
	oldRoot := filepath.Join(filepath.Dir(f.w.root), oldWindowsName)
	old := *f.w
	old.root = oldRoot
	c := vmwareConfig()
	c.ImagesDir = filepath.Join(oldRoot, "data", "iso")
	if err := old.Save(c); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"bin/owovm.exe", "bin/owovmctl.exe", "logs/owovm.log", "data/password"} {
		os.MkdirAll(filepath.Dir(filepath.Join(oldRoot, p)), 0o700)
		os.WriteFile(filepath.Join(oldRoot, p), []byte(p), 0o600)
	}
	os.MkdirAll(filepath.Join(oldRoot, "run"), 0o700)
	os.WriteFile(filepath.Join(oldRoot, "run", "supervisor.pid"), []byte("999"), 0o600)
	f.alive[999] = true
	f.rec.tasks[oldWindowsName] = true
	os.MkdirAll(filepath.Join(f.w.programData, oldWindowsName, "admin-state"), 0o700)
	os.WriteFile(filepath.Join(f.w.programData, oldWindowsName, "admin-state", "firewall.json"), []byte("{}"), 0o600)

	migrated, err := f.w.Migrate(f.binary, io.Discard)
	if err != nil || !migrated {
		t.Fatal(migrated, err)
	}
	if f.alive[999] {
		t.Error("old supervisor still running")
	}
	if f.rec.tasks[oldWindowsName] || !f.rec.tasks[taskName] {
		t.Errorf("tasks: %v", f.rec.tasks)
	}
	if _, err := os.Stat(oldRoot); err == nil {
		t.Error("old folder left behind")
	}
	for _, p := range []string{"bin/owohost.exe", "bin/owohostctl.exe", "logs/owohost.log", "data/password"} {
		if _, err := os.Stat(filepath.Join(f.w.root, p)); err != nil {
			t.Errorf("missing %s", p)
		}
	}
	if _, err := os.Stat(filepath.Join(f.w.root, "bin", "owovm.exe")); err == nil {
		t.Error("old program left behind")
	}
	got, err := f.w.Load()
	if err != nil || got.VMRestPassword != c.VMRestPassword || got.ImagesDir != filepath.Join(f.w.root, "data", "iso") {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(f.w.adminState(), "firewall.json")); err != nil {
		t.Error("firewall records not moved")
	}
	if !slices.Contains(f.rec.calls, "sc.exe delete OwOVMAdmin") || !slices.ContainsFunc(f.rec.calls, func(c string) bool {
		return strings.HasPrefix(c, "sc.exe create OwOHostAdmin") || strings.HasPrefix(c, "sc.exe config OwOHostAdmin")
	}) {
		t.Errorf("service calls: %v", f.rec.calls)
	}
	if running, _ := f.w.running(); !running {
		t.Error("panel not started again")
	}
}

func TestWindowsMigrateNeedsAdministratorForTheOldService(t *testing.T) {
	f := newWin(t)
	oldRoot := filepath.Join(filepath.Dir(f.w.root), oldWindowsName)
	os.MkdirAll(oldRoot, 0o700)
	os.WriteFile(filepath.Join(oldRoot, "config.json"), []byte("{}"), 0o600)
	if _, err := f.w.Migrate(f.binary, io.Discard); err == nil || !strings.Contains(err.Error(), "管理员") {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldRoot); err != nil {
		t.Fatal("touched the old folder")
	}
}

func TestSettingReadsTheOldNameUntilTheNewOneIsSet(t *testing.T) {
	t.Setenv("OWOVM_VMREST_USER", "old")
	if got := Setting("VMREST_USER"); got != "old" {
		t.Fatal(got)
	}
	t.Setenv("OWOHOST_VMREST_USER", "new")
	if got := Setting("VMREST_USER"); got != "new" {
		t.Fatal(got)
	}
}
