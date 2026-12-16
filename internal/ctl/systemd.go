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
		return errors.New("需要 root 权限，请用 sudo 运行")
	}
	return nil
}

func (s *systemd) ctl(args ...string) (string, error) { return s.run.Output("systemctl", args...) }

func (s *systemd) Install(o InstallOptions) error {
	if err := s.needRoot(); err != nil {
		return err
	}
	if o.Config.Source != "vmware" {
		return errors.New("Linux 服务只支持 vmware 数据源")
	}
	if o.Config.Endpoint == "" && o.VMUser != "" {
		// vmrest's socket, the same default install.sh writes.
		o.Config.Endpoint = "unix:///tmp/vmware-" + o.VMUser + "/vmrest.sock"
	}
	if err := o.Config.Validate(); err != nil {
		return err
	}
	if o.VMUser == "" || len(o.VMDirs) == 0 {
		return errors.New("需要虚拟机所属的用户和虚拟机所在的目录")
	}
	if _, err := os.Stat(o.Binary); err != nil {
		return fmt.Errorf("找不到 owohost 程序：%w", err)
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
	args := append([]string{filepath.Join(dir, "install.sh"), o.Binary, o.VMUser}, o.VMDirs...)
	if err := s.run.Attach(os.Stdin, os.Stdout, os.Stderr, "bash", args...); err != nil {
		return fmt.Errorf("install.sh 失败：%w", err)
	}
	if err := s.Save(o.Config); err != nil {
		return err
	}
	if err := s.writeAdmin(s.AdminEnabled(), o.VMUser); err != nil {
		return err
	}
	if o.NoAutostart {
		return s.SetAutostart(false)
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
		return fmt.Errorf("systemctl %s 失败：%s", verb, out)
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
			return fmt.Errorf("systemctl enable 失败：%s", out)
		}
		return nil
	}
	if out, err := s.ctl("disable", "--now", "owohost-update.path"); err != nil {
		return fmt.Errorf("systemctl disable 失败：%s", out)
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
func (s *systemd) LoginReady() bool {
	out, _ := s.ctl("is-active", adminUnit)
	return out == "active"
}

// writeAdmin writes the helper's unit from the copy built into this program, with the panel's user
// filled in (only that user may connect), then enables and restarts it so it runs the current program.
func (s *systemd) writeAdmin(full bool, user string) error {
	if user == "" {
		return errors.New("服务还没有安装，找不到运行用户")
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
		return fmt.Errorf("systemctl enable 失败：%s", out)
	}
	if out, err := s.ctl("restart", adminUnit); err != nil {
		return fmt.Errorf("systemctl restart 失败：%s", out)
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
		"/etc/systemd/system/owohost-guests.service", "/usr/local/bin/owohost", "/usr/local/bin/owohost.previous", "/usr/local/bin/owohostctl", "/usr/local/lib/owohost",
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
	}
	return nil
}

func (s *systemd) Start() error   { return s.act("start") }
func (s *systemd) Stop() error    { return s.act("stop") }
func (s *systemd) Restart() error { return s.act("restart") }

func (s *systemd) act(verb string) error {
	if out, err := s.ctl(verb, unitName); err != nil {
		return fmt.Errorf("systemctl %s %s 失败：%s", verb, unitName, out)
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
		return Config{}, fmt.Errorf("没有权限读取 %s，请用 sudo 运行：%w", s.Paths().Config, err)
	}
	if err != nil {
		return Config{}, fmt.Errorf("读不到 %s，服务可能还没有安装：%w", s.Paths().Config, err)
	}
	env := ParseEnv(string(raw))
	c := DefaultConfig()
	c.Source, c.DataDir = "vmware", s.Paths().Data
	c.Endpoint = env.Get("OWOHOST_ENDPOINT")
	if l := env.Get("OWOHOST_LISTEN"); l != "" {
		c.Listen = l
	}
	c.VMRestUser, c.VMRestPassword = env.Get("OWOHOST_VMREST_USER"), env.Get("OWOHOST_VMREST_PASSWORD")
	c.AlertWebhooks = strings.Fields(env.Get("OWOHOST_ALERT_WEBHOOKS"))
	words, err := SplitArgs(env.Get("OWOHOST_ARGS"))
	if err != nil {
		return c, fmt.Errorf("OWOHOST_ARGS 无法解析：%w", err)
	}
	c.ApplyArgs(words)
	return c, nil
}

// Save edits only the settings this tool owns and leaves the rest of the file as it was.
func (s *systemd) Save(c Config) error {
	if c.Source != "vmware" {
		return errors.New("Linux 服务只支持 vmware 数据源")
	}
	if err := c.Validate(); err != nil {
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
		return fmt.Errorf("%s 不是可运行的 owohost 程序：%w", binary, err)
	}
	if err := replaceProgram(s.Paths().Binary, binary); err != nil {
		return err
	}
	// The helper checks passwords for the panel, so it must run the new program too.
	return s.EnsureLogin()
}

func (s *systemd) Rollback() error {
	if err := s.needRoot(); err != nil {
		return err
	}
	return update.Rollback(s.Paths().Binary)
}

// VMRestCommand runs vmrest as the user that owns the virtual machines: vmrest keeps its account
// in that user's home, where the owohost-vmrest service reads it.
func (s *systemd) VMRestCommand() (command, env []string, err error) {
	if err := s.needRoot(); err != nil {
		return nil, nil, err
	}
	name := s.VMUser()
	if name == "" {
		return nil, nil, errors.New("服务还没有安装，找不到运行用户")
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
		return nil, nil, fmt.Errorf("找不到 vmrest，请先安装 VMware Workstation：%w", err)
	}
	env = append(os.Environ(), "HOME="+owner.HomeDir, "USER="+name, "LOGNAME="+name)
	return []string{runuser, "-u", name, "--", vmrest}, env, nil
}

// RestartVMRest restarts vmrest and the panel so that both use the account just saved.
func (s *systemd) RestartVMRest() error {
	if out, err := s.ctl("restart", "owohost-vmrest", unitName); err != nil {
		return fmt.Errorf("systemctl restart 失败：%s", out)
	}
	return nil
}

// VMDirs are the directories the installation was given, so a reinstall need not ask again.
func (s *systemd) VMDirs() []string {
	raw, err := os.ReadFile(s.path("/etc/systemd/system/owohost-guests.service"))
	if err != nil {
		return nil
	}
	return strings.Fields(unitValue(raw, "RequiresMountsFor"))
}

// VMUser is the user the panel runs as, the one that owns the virtual machines.
func (s *systemd) VMUser() string {
	raw, err := os.ReadFile(s.path("/etc/systemd/system/owohost.service"))
	if err != nil {
		return ""
	}
	return unitValue(raw, "User")
}

// replaceProgram puts new in place of current and keeps the old one as current+".previous".
func replaceProgram(current, next string) error {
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
