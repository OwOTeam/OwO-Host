package ctl

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"owohost/internal/i18n"
	"path/filepath"
	"strings"
	"time"

	"owohost/deploy"
)

// The panel was called OwO! VM ("owovm") before it became OwO! Host. Migrate moves an
// installation that still uses the old names; the root helper moves its own files (firewall
// table, sshd drop-in, SSH CA) when it next starts. Remove this after the release that follows
// the rename.

// oldUnits are the systemd units of the old installation, in the order they were started.
var oldUnits = []string{"owovm-guests", "owovm-vmrest", "owovm", "owovm-update.path", "owovm-admin"}

// newUnit names the unit that takes over from an old one.
func newUnit(old string) string { return strings.Replace(old, "owovm", unitName, 1) }

// moveDir renames old to new; a missing old is nothing to do, an existing new is a conflict.
func moveDir(old, new string) error {
	if _, err := os.Stat(old); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err := os.Stat(new); err == nil {
		return i18n.Errorf("%s and %s both exist; decide which one to keep first", old, new)
	}
	if err := os.MkdirAll(filepath.Dir(new), 0o755); err != nil {
		return err
	}
	return os.Rename(old, new)
}

// unitValue reads one key from a unit file.
func unitValue(raw []byte, key string) string {
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), key+"="); ok {
			return v
		}
	}
	return ""
}

// Migrate turns an OwO! VM installation into an OwO! Host one. Units that were enabled or running
// are enabled or started again under their new names; virtual machines keep running throughout.
func (s *systemd) Migrate(binary string, out io.Writer) (bool, error) {
	units := s.path("/etc/systemd/system")
	panel, err := os.ReadFile(filepath.Join(units, "owovm.service"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	if err := s.needRoot(); err != nil {
		return true, err
	}
	if _, err := os.Stat(filepath.Join(units, unitName+".service")); err == nil {
		return true, i18n.Errorf("owovm.service and owohost.service both exist; decide which one to keep first")
	}
	if _, err := binaryVersion(binary); err != nil {
		return true, i18n.Errorf("%s is not a runnable owohost program: %w", binary, err)
	}
	user := unitValue(panel, "User")
	guests, _ := os.ReadFile(filepath.Join(units, "owovm-guests.service"))
	dirs := unitValue(guests, "RequiresMountsFor")
	enabled, active := map[string]bool{}, map[string]bool{}
	for _, u := range oldUnits {
		e, _ := s.ctl("is-enabled", u)
		a, _ := s.ctl("is-active", u)
		enabled[u], active[u] = e == "enabled", a == "active"
	}
	fmt.Fprintln(out, i18n.T("Found an OwO! VM installation; migrating it to OwO! Host. VMs keep running."))

	// vmrest and the panel stop; machines started through vmrest keep running (KillMode=process).
	s.ctl("stop", "owovm", "owovm-update.path", "owovm-admin", "owovm-vmrest")
	for _, m := range [][2]string{{"/etc/owovm", "/etc/owohost"}, {"/var/lib/owovm", "/var/lib/owohost"}, {"/var/lib/owovm-admin", "/var/lib/owohost-admin"}} {
		if err := moveDir(s.path(m[0]), s.path(m[1])); err != nil {
			return true, err
		}
	}
	if err := s.renameEnv(); err != nil {
		return true, err
	}
	if err := s.installPrograms(binary); err != nil {
		return true, err
	}
	if err := s.writeUnits(user, dirs); err != nil {
		return true, err
	}
	// The old shutdown hook runs stop-guests.sh when it stops, which would shut every machine down.
	// Give it a harmless stop first, then remove it.
	if err := os.WriteFile(filepath.Join(units, "owovm-guests.service"), []byte("[Service]\nType=oneshot\nRemainAfterExit=yes\nExecStart=/bin/true\n"), 0o644); err != nil {
		return true, err
	}
	s.ctl("daemon-reload")
	s.ctl("stop", "owovm-guests")
	s.ctl(append([]string{"disable"}, oldUnits...)...)
	for _, name := range []string{"owovm.service", "owovm-vmrest.service", "owovm-guests.service", "owovm-update.path", "owovm-update.service", "owovm-admin.service"} {
		os.Remove(filepath.Join(units, name))
	}
	os.RemoveAll(s.path("/usr/local/lib/owovm"))
	s.ctl("daemon-reload")

	for _, u := range oldUnits[:4] {
		if enabled[u] {
			if out, err := s.ctl("enable", newUnit(u)); err != nil {
				return true, i18n.Errorf("systemctl enable %s failed: %s", newUnit(u), out)
			}
		}
		if active[u] {
			if out, err := s.ctl("start", newUnit(u)); err != nil {
				return true, i18n.Errorf("systemctl start %s failed: %s", newUnit(u), out)
			}
		}
	}
	// The helper moves the firewall and the SSH files when it starts.
	if enabled["owovm-admin"] || active["owovm-admin"] {
		if err := s.SetAdmin(true); err != nil {
			return true, err
		}
	}
	fmt.Fprintln(out, i18n.T("Migration finished: configuration in /etc/owohost, data in /var/lib/owohost, services renamed to owohost*."))
	fmt.Fprintln(out, i18n.T("The old commands owovm and owovmctl point to the new programs for now and are removed in the next version. Sign in again in the browser."))
	return true, nil
}

// renameEnv renames the OWOVM_ settings and the old paths in /etc/owohost/env.
func (s *systemd) renameEnv() error {
	file := s.Paths().Config
	raw, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	text := strings.NewReplacer("OWOVM_", "OWOHOST_", "/var/lib/owovm", "/var/lib/owohost", "/run/owovm-admin", "/run/owohost-admin").Replace(string(raw))
	return os.WriteFile(file, []byte(text), 0o600)
}

// installPrograms puts the new programs in place and leaves the old command names as links to
// them for one version.
func (s *systemd) installPrograms(binary string) error {
	bin := s.path("/usr/local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	pairs := [][2]string{{binary, "owohost"}}
	if ctlProgram := filepath.Join(filepath.Dir(binary), "owohostctl"); fileExists(ctlProgram) {
		pairs = append(pairs, [2]string{ctlProgram, "owohostctl"})
	}
	for _, p := range pairs {
		if err := copyProgram(p[0], filepath.Join(bin, p[1])); err != nil {
			return err
		}
	}
	for old, new := range map[string]string{"owovm": "owohost", "owovmctl": "owohostctl"} {
		link := filepath.Join(bin, old)
		os.Remove(link)
		if err := os.Symlink(new, link); err != nil {
			return err
		}
	}
	// The old program cannot run under the new names, so it is no rollback target.
	os.Remove(filepath.Join(bin, "owovm.previous"))
	return nil
}

// writeUnits writes the unit files and the shutdown script as install.sh does.
func (s *systemd) writeUnits(user, dirs string) error {
	fill := strings.NewReplacer("@USER@", user, "@VM_DIRS@", dirs)
	files := map[string]string{
		"owohost.service": "/etc/systemd/system/owohost.service", "owohost-vmrest.service": "/etc/systemd/system/owohost-vmrest.service",
		"owohost-guests.service": "/etc/systemd/system/owohost-guests.service", "owohost-update.path": "/etc/systemd/system/owohost-update.path",
		"owohost-update.service": "/etc/systemd/system/owohost-update.service", "stop-guests.sh": "/usr/local/lib/owohost/stop-guests.sh",
	}
	for name, dest := range files {
		data, err := deploy.Linux.ReadFile("linux/" + name)
		if err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(name, ".sh") {
			mode = 0o755
		}
		if err := os.MkdirAll(filepath.Dir(s.path(dest)), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(s.path(dest), []byte(fill.Replace(string(data))), mode); err != nil {
			return err
		}
	}
	return nil
}

func copyProgram(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	tmp := to + ".new"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, to)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// oldWindowsName is the folder and task name before the rename.
const oldWindowsName = "OwOVM"

// Migrate moves an OwO! VM installation of this Windows user: its folder, its logon task and, when
// it was installed, the firewall service (which needs an elevated owohostctl).
func (w *winTask) Migrate(binary string, out io.Writer) (bool, error) {
	oldRoot := filepath.Join(filepath.Dir(w.root), oldWindowsName)
	if !fileExists(filepath.Join(oldRoot, "config.json")) {
		return false, nil
	}
	if fileExists(w.Paths().Config) {
		return true, i18n.Errorf("both %s and %s are installed; decide which one to keep first", oldRoot, w.root)
	}
	if _, err := w.version(binary); err != nil {
		return true, i18n.Errorf("%s is not a runnable owohost program: %w", binary, err)
	}
	_, adminErr := w.run.Output("sc.exe", "query", "OwOVMAdmin")
	admin := adminErr == nil
	if admin && (w.elevated == nil || !w.elevated()) {
		return true, i18n.Errorf("the old version installed a firewall service, so migrating needs administrator rights: run owohostctl migrate in a terminal opened with \"Run as administrator\"")
	}
	fmt.Fprintln(out, i18n.T("Found an OwO! VM installation; migrating it to OwO! Host."))

	_, taskErr := w.run.Output("schtasks", "/Query", "/TN", oldWindowsName)
	task, enabled := taskErr == nil, true
	if xml, err := w.run.Output("schtasks", "/Query", "/TN", oldWindowsName, "/XML"); err == nil && strings.Contains(xml, "<Enabled>false</Enabled>") {
		enabled = false
	}
	old := &winTask{root: oldRoot, alive: w.alive}
	running, pid := old.running()
	if running {
		w.run.Output("schtasks", "/End", "/TN", oldWindowsName)
		for range 40 {
			if ok, _ := old.running(); !ok {
				break
			}
			w.wait(250 * time.Millisecond)
		}
		if ok, _ := old.running(); ok {
			if err := w.kill(pid); err != nil {
				return true, i18n.Errorf("cannot stop the old process %d: %w", pid, err)
			}
		}
	}
	if task {
		if out, err := w.run.Output("schtasks", "/Delete", "/TN", oldWindowsName, "/F"); err != nil {
			return true, i18n.Errorf("deleting the old scheduled task failed: %s", out)
		}
	}
	if admin {
		w.run.Output("sc.exe", "stop", "OwOVMAdmin")
		if out, err := w.run.Output("sc.exe", "delete", "OwOVMAdmin"); err != nil {
			return true, i18n.Errorf("deleting the old firewall service failed: %s", out)
		}
		if err := moveDir(filepath.Join(w.programData, oldWindowsName, "admin-state"), w.adminState()); err != nil {
			return true, err
		}
		os.RemoveAll(filepath.Join(w.programData, oldWindowsName))
		os.RemoveAll(filepath.Join(w.programFiles, oldWindowsName))
	}
	if err := moveDir(oldRoot, w.root); err != nil {
		return true, err
	}
	for _, name := range []string{"owovm.exe", "owovm.exe.previous", "owovmctl.exe"} {
		os.Remove(w.p("bin", name))
	}
	os.Rename(w.p("logs", "owovm.log"), w.Paths().Logs)
	if c, err := w.Load(); err == nil {
		c.VMDir = movedPath(c.VMDir, oldRoot, w.root)
		c.ImagesDir = movedPath(c.ImagesDir, oldRoot, w.root)
		if err := w.Save(c); err != nil {
			return true, err
		}
	}
	if err := replaceProgram(w.Paths().Binary, binary); err != nil {
		return true, err
	}
	if err := copyFile(w.self, w.ctlExe()); err != nil {
		return true, err
	}
	if task {
		if err := w.createTask(); err != nil {
			return true, err
		}
		if !enabled {
			if err := w.SetAutostart(false); err != nil {
				return true, err
			}
		}
	}
	if admin {
		if err := w.SetAdmin(true); err != nil {
			return true, err
		}
	}
	if running {
		if err := w.Start(); err != nil {
			return true, err
		}
	}
	fmt.Fprint(out, i18n.T("Migration finished: files are in %s and the scheduled task is renamed to %s. Sign in again in the browser.\n", w.root, taskName))
	return true, nil
}

// movedPath points a path inside the old folder at the same place in the new one.
func movedPath(path, oldRoot, newRoot string) string {
	if rest, ok := strings.CutPrefix(path, oldRoot); ok && (rest == "" || rest[0] == '\\' || rest[0] == '/') {
		return newRoot + rest
	}
	return path
}
