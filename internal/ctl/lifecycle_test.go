package ctl

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"owohost/internal/update"
)

// What systemd reads from a line is what parseEnvValue reads; values are written so that both get
// the original text back.
func TestArgsWithQuotesAndBackslashesRoundTrip(t *testing.T) {
	want := []string{"-vm-dir", `/srv/a "b" \c`, "-images", "/srv/it's", "", `\`}
	if got, err := SplitArgs(JoinArgs(want)); err != nil || !slices.Equal(got, want) {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := SplitArgs(`-x a\`); err == nil {
		t.Fatal("a backslash at the end has nothing to escape")
	}
}

func TestConfigRefusesWhatThePanelCannotStartWith(t *testing.T) {
	c := DefaultConfig()
	c.Hosts = []string{"面板.lan"}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "xn--") {
		t.Errorf("the certificate cannot hold this name: %v", err)
	}
	c.Hosts = []string{"xn--ehqx9qf66a.lan"}
	if err := c.Validate(); err != nil {
		t.Error(err)
	}
	c.VMDir = "/srv/a\nb"
	if c.Validate() == nil {
		t.Error("a line break would end the setting early")
	}

	s, _ := newSystemd(t, 0)
	c = vmwareConfig()
	c.Port = 443
	if err := s.Save(c); err == nil || !strings.Contains(err.Error(), "1024") {
		t.Fatalf("the panel runs without root: %v", err)
	}
	c.Port = 1024
	if err := s.Save(c); err != nil {
		t.Fatal(err)
	}
	// A host whose owner made a low port work keeps it when something else changes.
	env := s.Paths().Config
	raw, _ := os.ReadFile(env)
	os.WriteFile(env, []byte(strings.Replace(string(raw), "-port 1024", "-port 443", 1)), 0o600)
	c.Port, c.Terminal = 443, true
	if err := s.Save(c); err != nil {
		t.Fatal(err)
	}
}

func TestSystemdReinstallRestartsAfterSavingTheSettings(t *testing.T) {
	s, rec := newSystemd(t, 0)
	binary := filepath.Join(t.TempDir(), "owohost")
	os.WriteFile(binary, []byte("x"), 0o755)
	rec.answers["systemctl is-active owohost"] = "active"
	c := vmwareConfig()
	// No VM directory: it is optional.
	if err := s.Install(InstallOptions{Config: c, Binary: binary, VMUser: "vmadmin"}); err != nil {
		t.Fatal(err)
	}
	helper, panel := slices.Index(rec.calls, "systemctl restart owohost-admin"), slices.Index(rec.calls, "systemctl restart owohost-vmrest owohost")
	if helper < 0 || panel < helper || panel != len(rec.calls)-1 {
		t.Fatalf("the helper restarts first, the panel last: %v", rec.calls)
	}

	stopped, calls := newSystemd(t, 0)
	if err := stopped.Install(InstallOptions{Config: c, Binary: binary, VMUser: "vmadmin"}); err != nil {
		t.Fatal(err)
	}
	if calls.ran("systemctl restart owohost-vmrest") {
		t.Fatalf("a stopped panel stays stopped: %v", calls.calls)
	}
}

func TestSystemdUpdateAndRollbackMoveTheHelperBeforeThePanel(t *testing.T) {
	s, rec := newSystemd(t, 0)
	writeUnit(t, s)
	bin := s.Paths().Binary
	os.MkdirAll(filepath.Dir(bin), 0o755)
	os.WriteFile(bin, []byte("new"), 0o755)
	os.WriteFile(bin+".previous", []byte("old"), 0o755)
	restarts := func() string {
		var out []string
		for _, c := range rec.calls {
			if unit, ok := strings.CutPrefix(c, "systemctl restart "); ok {
				out = append(out, unit)
			}
		}
		rec.calls = nil
		return strings.Join(out, ",")
	}
	if err := s.RestartRunning(); err != nil || restarts() != "" {
		t.Fatalf("what is stopped stays stopped: %v", err)
	}
	rec.answers["systemctl is-active owohost-admin"] = "active"
	rec.answers["systemctl is-active owohost"] = "active"
	if err := s.RestartRunning(); err != nil {
		t.Fatal(err)
	}
	if got := restarts(); got != "owohost-admin,owohost" {
		t.Fatalf("update: %s", got)
	}
	if err := s.Rollback(); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(bin); string(raw) != "old" {
		t.Fatalf("%s", raw)
	}
	if got := restarts(); got != "owohost-admin,owohost" {
		t.Fatalf("rollback: %s", got)
	}
	if runtime.GOOS == "windows" {
		return // the stand-in program below is a shell script
	}
	next := filepath.Join(t.TempDir(), "owohost")
	os.WriteFile(next, []byte("#!/bin/sh\necho owohost v9.9.9\n"), 0o755)
	if err := s.Upgrade(next); err != nil {
		t.Fatal(err)
	}
	if got := restarts(); got != "owohost-admin,owohost" {
		t.Fatalf("upgrade: %s", got)
	}
}

func TestReplacingAProgramWithItselfKeepsTheRollbackCopy(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "owohost.exe")
	os.WriteFile(bin, []byte("current"), 0o755)
	os.WriteFile(bin+".previous", []byte("older"), 0o755)
	if err := replaceProgram(bin, bin); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(bin + ".previous"); string(raw) != "older" {
		t.Fatalf("%s", raw)
	}
}

func TestSystemdPurgeDeletesTheHelpersRecordsButNotWhatOtherServicesRead(t *testing.T) {
	s, _ := newSystemd(t, 0)
	state := s.path("/var/lib/owohost-admin")
	fill := func() {
		for _, name := range []string{"user_ca", "wireguard/wg0.json", "firewall.nft", "dns.conf"} {
			os.MkdirAll(filepath.Dir(filepath.Join(state, name)), 0o700)
			os.WriteFile(filepath.Join(state, name), []byte("x"), 0o600)
		}
	}
	if before, after := s.UninstallNotes(true); before+after != "" {
		t.Fatalf("nothing to say without records: %s %s", before, after)
	}
	os.MkdirAll(s.path("/etc/wireguard"), 0o700)
	os.WriteFile(s.path("/etc/wireguard/wg0.conf"), []byte("x"), 0o600)
	os.MkdirAll(s.path("/etc/systemd/system"), 0o755)
	os.WriteFile(s.path("/etc/systemd/system/owohost-firewall.service"), []byte("x"), 0o644)
	fill()
	if before, after := s.UninstallNotes(false); before != "" || !strings.Contains(after, state) {
		t.Fatalf("keeping the key must be said: %q %q", before, after)
	}
	if err := s.Uninstall(false); err != nil || !fileExists(filepath.Join(state, "user_ca")) {
		t.Fatalf("without -purge the records stay: %v", err)
	}
	if before, _ := s.UninstallNotes(true); !strings.Contains(before, "SSH") || !strings.Contains(before, "WireGuard") {
		t.Fatalf("%q", before)
	}
	if err := s.Uninstall(true); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"user_ca": false, "wireguard": false, "dns.conf": false, "firewall.nft": true} {
		if fileExists(filepath.Join(state, name)) != want {
			t.Errorf("%s: want kept %v", name, want)
		}
	}
	if !fileExists(s.path("/etc/wireguard/wg0.conf")) {
		t.Error("/etc/wireguard is never touched")
	}
	os.Remove(s.path("/etc/systemd/system/owohost-firewall.service"))
	if err := s.Uninstall(true); err != nil || fileExists(state) {
		t.Errorf("nothing reads the folder any more: %v", err)
	}
}

func TestWindowsUninstallRemovesTheFirewallService(t *testing.T) {
	f := newWin(t)
	f.w.programFiles, f.w.programData = t.TempDir(), t.TempDir()
	if err := f.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f.binary, Start: true}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{f.w.adminProgram(), filepath.Join(f.w.adminState(), "services.json")} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	if err := f.w.Uninstall(false); err == nil || !strings.Contains(err.Error(), "管理员") || !f.rec.tasks[taskName] || !fileExists(f.w.Paths().Binary) {
		t.Fatalf("without administrator rights nothing may be removed: %v", err)
	}
	f.w.elevated = func() bool { return true }
	if _, after := f.w.UninstallNotes(false); !strings.Contains(after, f.w.adminState()) {
		t.Fatalf("%q", after)
	}
	if err := f.w.Uninstall(false); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.rec.calls, "sc.exe delete "+AdminServiceName) || fileExists(f.w.adminProgram()) || !fileExists(f.w.adminState()) {
		t.Fatalf("the service and its program go, its records stay: %v", f.rec.calls)
	}
	f.rec.noHelper = true
	if err := f.w.Uninstall(true); err != nil || fileExists(f.w.adminState()) {
		t.Fatalf("purge removes the records too: %v", err)
	}
}

func TestWindowsReinstallRestartsARunningPanel(t *testing.T) {
	f := newWin(t)
	f.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f.binary, Start: true})
	if err := f.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f.binary}); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.w.State(); !st.Running {
		t.Fatal("it was running, so it runs again")
	}
}

// The documented way to uninstall is the installed program, which Windows does not delete while it runs.
func TestWindowsUninstallMovesTheRunningProgramAside(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TMP", os.Getenv("TMPDIR"))
	f := newWin(t)
	if err := f.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f.binary}); err != nil {
		t.Fatal(err)
	}
	if _, after := f.w.UninstallNotes(true); after != "" {
		t.Fatalf("run from the package it leaves nothing: %q", after)
	}
	f.w.self, f.rec.noHelper = f.w.ctlExe(), true
	_, after := f.w.UninstallNotes(true)
	if err := f.w.Uninstall(true); err != nil {
		t.Fatal(err)
	}
	if !fileExists(f.w.asidePath()) || !strings.Contains(after, f.w.asidePath()) || fileExists(f.w.root) {
		t.Fatalf("moved aside, named and nothing else left: %q", after)
	}
}

func TestWindowsRollbackWithoutAnEarlierVersionKeepsThePanelRunning(t *testing.T) {
	f := newWin(t)
	f.w.Install(InstallOptions{Config: vmwareConfig(), Binary: f.binary, Start: true})
	if err := f.w.Rollback(); !errors.Is(err, update.ErrNoPrevious) {
		t.Fatal(err)
	}
	if st, _ := f.w.State(); !st.Running {
		t.Fatal("nothing changed, so it must still run")
	}
}
