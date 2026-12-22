package ctl

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"owohost/internal/i18n"
	"path/filepath"
	"strconv"
	"strings"

	"owohost/deploy"
	"owohost/internal/services"
	"owohost/internal/update"
)

// systemd manages the panel as the services install.sh creates. root prefixes every path and is
// empty in real use, so tests can run on a scratch directory.
type systemd struct {
	run  Runner
	root string
	euid func() int
}

const unitName = "owohost"

func (s *systemd) path(p string) string { return filepath.Join(s.root, filepath.FromSlash(p)) }
func (s *systemd) Name() string         { return "systemd" }
func (s *systemd) Paths() Paths {
	return Paths{
		Binary: s.path("/usr/local/bin/owohost"),
		Data:   s.path("/var/lib/owohost"),
		Config: s.path("/etc/owohost/env"),
	}
}

func (s *systemd) needRoot() error {
	if s.euid() != 0 {
		return i18n.Errorf("root rights are needed; run with sudo")
	}
	return nil
}

func (s *systemd) ctl(args ...string) (string, error) { return s.run.Output("systemctl", args...) }

func (s *systemd) active(unit string) bool {
	out, _ := s.ctl("is-active", unit)
	return out == "active"
}

// check says whether the service can run with c. A port below 1024 that is already in use here was
// made to work by the host's owner, so it does not block other changes.
func (s *systemd) check(c Config) error {
	if c.Source != "vmware" {
		return i18n.Errorf("the Linux service supports only the vmware data source, which also works without VMware Workstation")
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if c.Port < 1024 {
		if saved, err := s.Load(); err != nil || saved.Port != c.Port {
			return i18n.Errorf("ports below 1024 need root and the panel runs without it; choose 1024 to 65535")
		}
	}
	return nil
}

func (s *systemd) Install(o InstallOptions) error {
	if err := s.needRoot(); err != nil {
		return err
	}
	if o.Config.Endpoint == "" && o.VMUser != "" {
		// vmrest's socket, the same default install.sh writes.
		o.Config.Endpoint = "unix:///tmp/vmware-" + o.VMUser + "/vmrest.sock"
	}
	if err := s.check(o.Config); err != nil {
		return err
	}
	if o.VMUser == "" {
		return i18n.Errorf("the user the panel runs as is required: add -vm-user <user>")
	}
	if _, err := os.Stat(o.Binary); err != nil {
		return i18n.Errorf("cannot find the owohost program: %w", err)
	}
	dir, err := os.MkdirTemp("", "owohostctl-install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := fs.WalkDir(deploy.Linux, "linux", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := deploy.Linux.ReadFile(p)
		if err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(p, ".sh") {
			mode = 0o755
		}
		return os.WriteFile(filepath.Join(dir, filepath.Base(p)), data, mode)
	}); err != nil {
		return err
	}
	running := s.active(unitName)
	args := append([]string{filepath.Join(dir, "install.sh"), "--no-restart", o.Binary, o.VMUser}, o.VMDirs...)
	if err := s.run.Attach(os.Stdin, os.Stdout, os.Stderr, "bash", args...); err != nil {
		return i18n.Errorf("install.sh failed: %w", err)
	}
	if err := s.Save(o.Config); err != nil {
		return err
	}
	if err := s.writeAdmin(s.AdminEnabled(), o.VMUser); err != nil {
		return err
	}
	if err := s.SetAutostart(!o.NoAutostart); err != nil {
		return err
	}
	if running {
		// Last, so the panel starts with the settings just saved and finds the new helper.
		return s.RestartVMRest()
	}
	return nil
}

// SetAutostart changes whether the panel and the vmrest service it needs start at boot. The
// shutdown hook owohost-guests is left alone: it only acts when the host stops.
func (s *systemd) SetAutostart(on bool) error {
	if err := s.needRoot(); err != nil {
		return err
	}
	verb := "disable"
	if on {
		verb = "enable"
	}
	if out, err := s.ctl(verb, unitName, "owohost-vmrest"); err != nil {
		return i18n.Errorf("systemctl %s failed: %s", verb, out)
	}
	return nil
}

// SetAutoApply turns the unattended installation of verified updates on or off. The units are
// written from the copies built into this program, so it also upgrades an older installation.
func (s *systemd) SetAutoApply(on bool) error {
	if err := s.needRoot(); err != nil {
		return err
	}
	if on {
		for _, name := range []string{"owohost-update.path", "owohost-update.service"} {
			data, err := deploy.Linux.ReadFile("linux/" + name)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(s.path("/etc/systemd/system"), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(s.path("/etc/systemd/system/"+name), data, 0o644); err != nil {
				return err
			}
		}
		s.ctl("daemon-reload")
		if out, err := s.ctl("enable", "--now", "owohost-update.path"); err != nil {
			return i18n.Errorf("systemctl enable failed: %s", out)
		}
		return nil
	}
	if out, err := s.ctl("disable", "--now", "owohost-update.path"); err != nil {
		return i18n.Errorf("systemctl disable failed: %s", out)
	}
	return nil
}

// SetAdmin turns the host access pages on or off. The root helper keeps running either way: on
// Linux it also checks passwords when someone signs in to the panel.
func (s *systemd) SetAdmin(on bool) error {
	if err := s.needRoot(); err != nil {
		return err
	}
	return s.writeAdmin(on, s.VMUser())
}

// EnsureLogin makes sure the helper runs the installed program, keeping the host access choice.
func (s *systemd) EnsureLogin() error {
	if err := s.needRoot(); err != nil {
		return err
	}
	return s.writeAdmin(s.AdminEnabled(), s.VMUser())
}

// LoginReady reports whether the helper that checks passwords is running.
func (s *systemd) LoginReady() bool { return s.active(adminUnit) }

// writeAdmin writes the helper's unit from the copy built into this program, with the panel's user
// filled in (only that user may connect), then enables and restarts it so it runs the current program.
func (s *systemd) writeAdmin(full bool, user string) error {
	if user == "" {
		return i18n.Errorf("the service is not installed yet, so its user is unknown")
	}
	data, err := deploy.Linux.ReadFile("linux/" + adminUnit + ".service")
	if err != nil {
		return err
	}
	port := 8780
	if c, err := s.Load(); err == nil && c.ListenPort() > 0 {
		port = c.ListenPort()
	}
	access := "auth"
	if full {
		access = "full"
	}
	unit := strings.NewReplacer("@USER@", user, "@PORT@", strconv.Itoa(port), "@ACCESS@", access).Replace(string(data))
	if err := os.MkdirAll(s.path("/etc/systemd/system"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(s.adminUnitFile(), []byte(unit), 0o644); err != nil {
		return err
	}
	s.ctl("daemon-reload")
	if out, err := s.ctl("enable", adminUnit); err != nil {
		return i18n.Errorf("systemctl enable failed: %s", out)
	}
	if out, err := s.ctl("restart", adminUnit); err != nil {
		return i18n.Errorf("systemctl restart failed: %s", out)
	}
	return nil
}

func (s *systemd) adminUnitFile() string {
	return s.path("/etc/systemd/system/" + adminUnit + ".service")
}

// AdminEnabled reports whether the host access pages are on. A unit from before sign-in moved to
// the helper has no -access: it was written by admin on.
func (s *systemd) AdminEnabled() bool {
	if out, _ := s.ctl("is-enabled", adminUnit); out != "enabled" {
		return false
	}
	unit, err := os.ReadFile(s.adminUnitFile())
	return err == nil && (strings.Contains(string(unit), "-access full") || !strings.Contains(string(unit), "-access"))
}

const adminUnit = "owohost-admin"

// AutoApplyEnabled reports whether the path unit is enabled.
func (s *systemd) AutoApplyEnabled() bool {
	out, _ := s.ctl("is-enabled", "owohost-update.path")
	return out == "enabled"
}

// UninstallNotes says what uninstalling does to the helper's records: before is for the question,
// after for the end. Both are empty when there are none.
func (s *systemd) UninstallNotes(purge bool) (before, after string) {
	if !fileExists(s.adminState()) {
		return "", ""
	}
	if purge {
		return i18n.T("This also deletes %s for good: the key of the SSH certificate authority, and the panel's WireGuard records and configuration backups.", s.adminState()),
			i18n.T("Kept: /etc/wireguard, and WireGuard, the firewall and internal DNS as they are set up now. SSH certificates already issued stay valid until they expire.")
	}
	return "", i18n.T("Kept: %s, with the key of the SSH certificate authority and the panel's WireGuard records. A new installation uses them again; delete the folder yourself if you no longer need them.", s.adminState())
}

// purgeAdminState deletes the helper's records. Two files stay while the services that read them at
// boot are installed: without firewall.nft the host would come up unprotected, without dns.conf the
// devices on WireGuard would lose their DNS.
func (s *systemd) purgeAdminState() error {
	entries, err := os.ReadDir(s.adminState())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		if unit := map[string]string{"firewall.nft": "owohost-firewall", "dns.conf": "owohost-dns"}[e.Name()]; unit != "" && fileExists(s.path("/etc/systemd/system/"+unit+".service")) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(s.adminState(), e.Name())); err != nil {
			return err
		}
	}
	os.Remove(s.adminState()) // only succeeds when it is empty
	return nil
}

func (s *systemd) Uninstall(purge bool) error {
	if err := s.needRoot(); err != nil {
		return err
	}
	// owohost-guests is only disabled, never stopped: stopping it shuts down every running virtual machine.
	s.ctl("disable", "--now", "owohost")
	s.ctl("disable", "--now", "owohost-vmrest")
	s.ctl("disable", "owohost-guests")
	s.ctl("disable", "--now", "owohost-update.path")
	s.ctl("disable", "--now", adminUnit)
	for _, p := range []string{"/etc/systemd/system/owohost-update.path", "/etc/systemd/system/owohost-admin.service", "/etc/systemd/system/owohost-update.service", "/etc/systemd/system/owohost.service", "/etc/systemd/system/owohost-vmrest.service",
		"/etc/systemd/system/owohost-guests.service", "/usr/local/bin/owohost", "/usr/local/bin/owohost.previous", "/usr/local/bin/owohostctl", "/usr/local/bin/owohostctl.previous", "/usr/local/lib/owohost",
		"/usr/local/bin/owovm", "/usr/local/bin/owovmctl"} {
		if err := os.RemoveAll(s.path(p)); err != nil {
			return err
		}
	}
	s.ctl("daemon-reload")
	if purge {
		for _, p := range []string{"/etc/owohost", "/var/lib/owohost"} {
			if err := os.RemoveAll(s.path(p)); err != nil {
				return err
			}
		}
		return s.purgeAdminState()
	}
	return nil
}

func (s *systemd) Start() error   { return s.act("start") }
func (s *systemd) Stop() error    { return s.act("stop") }
func (s *systemd) Restart() error { return s.act("restart") }

// RestartRunning restarts the helper before the panel: a new panel may ask for something an old
// helper does not know.
func (s *systemd) RestartRunning() error {
	for _, unit := range []string{adminUnit, unitName} {
		if !s.active(unit) {
			continue
		}
		if out, err := s.ctl("restart", unit); err != nil {
			return i18n.Errorf("systemctl %s %s failed: %s", "restart", unit, out)
		}
	}
	return nil
}

func (s *systemd) act(verb string) error {
	if out, err := s.ctl(verb, unitName); err != nil {
		return i18n.Errorf("systemctl %s %s failed: %s", verb, unitName, out)
	}
	return nil
}

func (s *systemd) State() (State, error) {
	var st State
	if _, err := os.Stat(s.path("/etc/systemd/system/owohost.service")); err != nil {
		return st, nil
	}
	st.Installed = true
	active, _ := s.ctl("is-active", unitName)
	enabled, _ := s.ctl("is-enabled", unitName)
	st.Running, st.Enabled, st.Detail = active == "active", enabled == "enabled", active
	if pid, err := s.ctl("show", unitName, "-p", "MainPID", "--value"); err == nil {
		fmt.Sscan(pid, &st.PID)
	}
	return st, nil
}

func (s *systemd) Logs(_ context.Context, lines int, follow bool, out io.Writer) error {
	args := []string{"-u", unitName, "-n", fmt.Sprint(lines), "--no-pager"}
	if follow {
		args = append(args, "-f")
	}
	return s.run.Attach(nil, out, out, "journalctl", args...)
}

func (s *systemd) Load() (Config, error) {
	raw, err := os.ReadFile(s.Paths().Config)
	if errors.Is(err, fs.ErrPermission) {
		return Config{}, i18n.Errorf("no permission to read %s; run with sudo: %w", s.Paths().Config, err)
	}
	if err != nil {
		return Config{}, i18n.Errorf("cannot read %s; the service may not be installed yet: %w", s.Paths().Config, err)
	}
	env := ParseEnv(string(raw))
	c := DefaultConfig()
	c.Source, c.DataDir = "vmware", s.Paths().Data
	c.Endpoint = env.Get("OWOHOST_ENDPOINT")
	if l := env.Get("OWOHOST_LISTEN"); l != "" {
		c.Listen = l
	}
	c.Language = env.Get("OWOHOST_LANG")
	c.VMRestUser, c.VMRestPassword = env.Get("OWOHOST_VMREST_USER"), env.Get("OWOHOST_VMREST_PASSWORD")
	c.AlertWebhooks = strings.Fields(env.Get("OWOHOST_ALERT_WEBHOOKS"))
	words, err := SplitArgs(env.Get("OWOHOST_ARGS"))
	if err != nil {
		return c, i18n.Errorf("cannot parse OWOHOST_ARGS: %w", err)
	}
	c.ApplyArgs(words)
	return c, nil
}

// Save edits only the settings this tool owns and leaves the rest of the file as it was.
func (s *systemd) Save(c Config) error {
	if err := s.check(c); err != nil {
		return err
	}
	file := s.Paths().Config
	raw, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	env := ParseEnv(string(raw))
	env.Set("OWOHOST_ENDPOINT", c.Endpoint)
	env.Set("OWOHOST_LISTEN", c.Listen)
	env.Set("OWOHOST_LANG", c.Language)
	env.Set("OWOHOST_VMREST_USER", c.VMRestUser)
	env.Set("OWOHOST_VMREST_PASSWORD", c.VMRestPassword)
	env.Set("OWOHOST_ALERT_WEBHOOKS", strings.Join(c.AlertWebhooks, " "))
	env.Set("OWOHOST_ARGS", JoinArgs(c.Args(s.Paths().Data, false)))
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, []byte(env.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

func (s *systemd) Upgrade(binary string) error {
	if err := s.needRoot(); err != nil {
		return err
	}
	if _, err := binaryVersion(binary); err != nil {
		return i18n.Errorf("%s is not a runnable owohost program: %w", binary, err)
	}
	if err := replaceProgram(s.Paths().Binary, binary); err != nil {
		return err
	}
	// The helper checks passwords for the panel, so it must run the new program too, and first.
	if err := s.EnsureLogin(); err != nil {
		return err
	}
	if s.active(unitName) {
		return s.Restart()
	}
	return nil
}

func (s *systemd) Rollback() error {
	if err := s.needRoot(); err != nil {
		return err
	}
	if err := update.Rollback(s.Paths().Binary); err != nil {
		return err
	}
	return s.RestartRunning()
}

// VMRestCommand runs vmrest as the user that owns the virtual machines: vmrest keeps its account
// in that user's home, where the owohost-vmrest service reads it.
func (s *systemd) VMRestCommand() (command, env []string, err error) {
	if err := s.needRoot(); err != nil {
		return nil, nil, err
	}
	name := s.VMUser()
	if name == "" {
		return nil, nil, i18n.Errorf("the service is not installed yet, so its user is unknown")
	}
	owner, err := user.Lookup(name)
	if err != nil {
		return nil, nil, err
	}
	runuser, err := exec.LookPath("runuser")
	if err != nil {
		return nil, nil, err
	}
	vmrest, err := exec.LookPath("vmrest")
	if err != nil {
		return nil, nil, i18n.Errorf("cannot find vmrest; install VMware Workstation first: %w", err)
	}
	env = append(os.Environ(), "HOME="+owner.HomeDir, "USER="+name, "LOGNAME="+name)
	return []string{runuser, "-u", name, "--", vmrest}, env, nil
}

// RestartVMRest restarts vmrest and the panel so that both use the account just saved.
func (s *systemd) RestartVMRest() error {
	if out, err := s.ctl("restart", "owohost-vmrest", unitName); err != nil {
		return i18n.Errorf("systemctl restart failed: %s", out)
	}
	return nil
}

// VMDirs are the directories the installation was given, so a reinstall need not ask again.
func (s *systemd) VMDirs() []string {
	raw, err := os.ReadFile(s.path("/etc/systemd/system/owohost-guests.service"))
	if err != nil {
		return nil
	}
	// Written by install.sh: quoted where needed, % doubled.
	dirs, err := SplitArgs(unitValue(raw, "RequiresMountsFor"))
	if err != nil {
		return nil
	}
	for i := range dirs {
		dirs[i] = strings.ReplaceAll(dirs[i], "%%", "%")
	}
	return dirs
}

// VMUser is the user the panel runs as, the one that owns the virtual machines.
func (s *systemd) VMUser() string {
	raw, err := os.ReadFile(s.path("/etc/systemd/system/owohost.service"))
	if err != nil {
		return ""
	}
	return unitValue(raw, "User")
}

// replaceProgram puts new in place of current and keeps the old one as current+".previous". Given the
// installed program itself it does nothing, so the version to roll back to is not lost.
func replaceProgram(current, next string) error {
	if a, err := os.Stat(current); err == nil {
		if b, err := os.Stat(next); err == nil && os.SameFile(a, b) {
			return nil
		}
	}
	data, err := os.ReadFile(next)
	if err != nil {
		return err
	}
	staged := current + ".new"
	if err := os.WriteFile(staged, data, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(current); err == nil {
		if err := os.Rename(current, current+".previous"); err != nil {
			os.Remove(staged)
			return err
		}
	}
	if err := os.Rename(staged, current); err != nil {
		os.Rename(current+".previous", current)
		os.Remove(staged)
		return err
	}
	return nil
}

// adminState is the helper's own folder, which only root may write.
func (s *systemd) adminState() string { return s.path("/var/lib/owohost-admin") }

// AllowedServices are the system services the panel may start and stop.
func (s *systemd) AllowedServices() ([]string, error) { return services.Allowed(s.adminState()) }

func (s *systemd) SetAllowedServices(names []string) error {
	return services.SetAllowed(s.adminState(), names)
}
