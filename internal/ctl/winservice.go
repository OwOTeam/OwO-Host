package ctl

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"owohost/internal/i18n"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"owohost/internal/update"
)

const (
	taskName          = "OwOHost"
	defaultVMRestPath = `C:\Program Files (x86)\VMware\VMware Workstation\vmrest.exe`
	logLimit          = 5 << 20
)

// winTask runs the panel for one Windows user. A hidden scheduled task starts owohostctl at logon;
// owohostctl, acting as a small supervisor, keeps owohost (and optionally vmrest) running and
// writes their output to a log file. Everything lives under the user's profile, so no
// administrator rights are needed and the panel can update its own program file.
type winTask struct {
	run  Runner
	root string
	user string
	self string // the owohostctl program to install beside the panel

	protect   func([]byte) ([]byte, error) // encrypts a secret for this user only
	unprotect func([]byte) ([]byte, error)
	alive     func(pid int) bool // is this process still the supervisor
	kill      func(pid int) error
	start     Starter // launches a child inside a job object that ends with the supervisor
	wait      func(time.Duration)
	version   func(binary string) (string, error)

	elevated     func() bool // run as administrator; the firewall service needs it
	programFiles string      // %ProgramFiles%, where the service's program goes
	programData  string      // %ProgramData%, where the service keeps its records
}

func (w *winTask) p(parts ...string) string {
	return filepath.Join(append([]string{w.root}, parts...)...)
}
func (w *winTask) Name() string { return i18n.T("Scheduled task") }
func (w *winTask) Paths() Paths {
	return Paths{Binary: w.p("bin", "owohost.exe"), Data: w.p("data"), Logs: w.p("logs", "owohost.log"), Config: w.p("config.json")}
}
func (w *winTask) ctlExe() string  { return w.p("bin", "owohostctl.exe") }
func (w *winTask) pidFile() string { return w.p("run", "supervisor.pid") }

func (w *winTask) Install(o InstallOptions) error {
	c := o.Config
	if c.Source == "vmware" && c.Endpoint == "" {
		c.Endpoint = "http://127.0.0.1:8697"
	}
	if c.ManageVMRest && c.VMRestPath == "" {
		c.VMRestPath = defaultVMRestPath
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if _, err := w.version(o.Binary); err != nil {
		return i18n.Errorf("%s is not a runnable owohost program: %w", o.Binary, err)
	}
	if c.ManageVMRest {
		if _, err := os.Stat(c.VMRestPath); err != nil {
			return i18n.Errorf("cannot find vmrest: %s", c.VMRestPath)
		}
	}
	running, _ := w.running()
	if running {
		if err := w.Stop(); err != nil {
			return err
		}
	}
	for _, dir := range []string{"bin", "data", "logs", "run"} {
		if err := os.MkdirAll(w.p(dir), 0o700); err != nil {
			return err
		}
	}
	if err := replaceProgram(w.Paths().Binary, o.Binary); err != nil {
		return err
	}
	if err := replaceProgram(w.ctlExe(), w.self); err != nil {
		return err
	}
	if err := w.Save(c); err != nil {
		return err
	}
	if err := w.createTask(); err != nil {
		return err
	}
	if o.NoAutostart {
		if err := w.SetAutostart(false); err != nil {
			return err
		}
	}
	if o.Start || running {
		return w.Start()
	}
	return nil
}

// createTask registers the logon task that starts the supervisor.
func (w *winTask) createTask() error {
	file := w.p("task.xml")
	if err := os.WriteFile(file, UTF16LE(TaskXML(w.user, w.ctlExe(), `run-panel -root "`+w.root+`"`, w.root)), 0o600); err != nil {
		return err
	}
	defer os.Remove(file)
	if out, err := w.run.Output("schtasks", "/Create", "/TN", taskName, "/XML", file, "/F"); err != nil {
		return i18n.Errorf("creating the scheduled task failed: %s", out)
	}
	return nil
}

// SetAutostart enables or disables the logon task. Windows starts it when the user signs in, so
// "at boot" needs automatic sign-in on that account.
func (w *winTask) SetAutostart(on bool) error {
	flag := "/DISABLE"
	if on {
		flag = "/ENABLE"
	}
	if out, err := w.run.Output("schtasks", "/Change", "/TN", taskName, flag); err != nil {
		return i18n.Errorf("changing the scheduled task failed (it may not be installed): %s", out)
	}
	return nil
}

func (w *winTask) Uninstall(purge bool) error {
	// The helper runs as SYSTEM and its files belong to administrators, and the tool that could
	// remove them later is about to be deleted: they go first, or nothing does.
	_, missing := w.run.Output("sc.exe", "query", AdminServiceName)
	var helper []string
	if dir := filepath.Dir(w.adminProgram()); w.programFiles != "" && fileExists(dir) {
		helper = append(helper, dir)
	}
	if dir := filepath.Dir(w.adminState()); purge && w.programData != "" && fileExists(dir) {
		helper = append(helper, dir)
	}
	if missing == nil || len(helper) > 0 {
		if w.elevated == nil || !w.elevated() {
			return i18n.Errorf("removing the firewall service and its files needs administrator rights: run this again in a terminal opened with \"Run as administrator\"")
		}
		if missing == nil {
			if err := w.SetAdmin(false); err != nil {
				return err
			}
		}
		for _, dir := range helper {
			if err := w.removeSoon(dir); err != nil {
				return err
			}
		}
	}
	if running, _ := w.running(); running {
		if err := w.Stop(); err != nil {
			return err
		}
	}
	if st, _ := w.State(); st.Installed {
		if out, err := w.run.Output("schtasks", "/Delete", "/TN", taskName, "/F"); err != nil {
			return i18n.Errorf("deleting the scheduled task failed: %s", out)
		}
	}
	if w.runsInstalled() {
		if err := os.Rename(w.self, w.asidePath()); err != nil {
			return err
		}
	}
	if purge {
		return w.removeSoon(w.root)
	}
	for _, p := range []string{w.p("bin"), w.p("run")} {
		if err := w.removeSoon(p); err != nil {
			return err
		}
	}
	return nil
}

// runsInstalled says whether this is the installed owohostctl. Windows does not delete a program
// that is running, but lets it be moved, so uninstalling moves it out of the way first.
func (w *winTask) runsInstalled() bool { return strings.EqualFold(filepath.Clean(w.self), w.ctlExe()) }

func (w *winTask) asidePath() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("owohostctl-%d.exe", os.Getpid()))
}

// UninstallNotes says what uninstalling leaves; see the systemd one.
func (w *winTask) UninstallNotes(purge bool) (before, after string) {
	var notes []string
	if !purge && w.programData != "" && fileExists(w.adminState()) {
		notes = append(notes, i18n.T("Kept: %s, with the services the panel may start and stop. A new installation uses it again.", w.adminState()))
	}
	if w.runsInstalled() {
		notes = append(notes, i18n.T("Windows cannot delete a program while it runs, so this one was moved to %s. You can delete it now.", w.asidePath()))
	}
	return "", strings.Join(notes, "\n")
}

// removeSoon deletes dir, waiting for a program in it that is still ending.
func (w *winTask) removeSoon(dir string) error {
	return w.soon(func() error { return os.RemoveAll(dir) })
}

// soon tries for up to 10 seconds: Windows holds a program's file for a moment after it was stopped.
func (w *winTask) soon(change func() error) (err error) {
	for range 40 {
		if err = change(); err == nil {
			return nil
		}
		w.wait(250 * time.Millisecond)
	}
	return err
}

func (w *winTask) running() (bool, int) {
	raw, err := os.ReadFile(w.pidFile())
	if err != nil {
		return false, 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return false, 0
	}
	return w.alive(pid), pid
}

func (w *winTask) Start() error {
	if running, _ := w.running(); running {
		return nil
	}
	if out, err := w.run.Output("schtasks", "/Run", "/TN", taskName); err != nil {
		return i18n.Errorf("start failed (it may not be installed): %s", out)
	}
	for range 40 {
		if running, _ := w.running(); running {
			return nil
		}
		w.wait(250 * time.Millisecond)
	}
	return i18n.Errorf("the scheduled task was triggered but the program did not appear within 10 seconds; check owohostctl logs")
}

func (w *winTask) Stop() error {
	running, pid := w.running()
	if !running {
		return nil
	}
	w.run.Output("schtasks", "/End", "/TN", taskName)
	for range 40 {
		if ok, _ := w.running(); !ok {
			return nil
		}
		w.wait(250 * time.Millisecond)
	}
	if err := w.kill(pid); err != nil {
		return i18n.Errorf("cannot stop process %d: %w", pid, err)
	}
	return nil
}

func (w *winTask) Restart() error {
	if err := w.Stop(); err != nil {
		return err
	}
	return w.Start()
}

func (w *winTask) RestartRunning() error {
	if running, _ := w.running(); !running {
		return nil
	}
	return w.Restart()
}

func (w *winTask) State() (State, error) {
	var st State
	if _, err := w.run.Output("schtasks", "/Query", "/TN", taskName); err != nil {
		return st, nil
	}
	st.Installed, st.Enabled = true, true
	// The task definition says <Enabled>false</Enabled> in its settings once it is disabled.
	if xml, err := w.run.Output("schtasks", "/Query", "/TN", taskName, "/XML"); err == nil && strings.Contains(xml, "<Enabled>false</Enabled>") {
		st.Enabled = false
	}
	st.Running, st.PID = w.running()
	if st.Running {
		st.Detail = "running"
	}
	return st, nil
}

func (w *winTask) Logs(ctx context.Context, lines int, follow bool, out io.Writer) error {
	return tailFile(ctx, w.Paths().Logs, lines, follow, out)
}

func (w *winTask) Load() (Config, error) {
	raw, err := os.ReadFile(w.Paths().Config)
	if err != nil {
		return Config{}, i18n.Errorf("cannot read %s; not installed yet: %w", w.Paths().Config, err)
	}
	c := DefaultConfig()
	c.DataDir = w.Paths().Data
	if err := json.Unmarshal(raw, &c); err != nil {
		return c, i18n.Errorf("the configuration file is damaged: %w", err)
	}
	if secret, err := os.ReadFile(w.p("config.secret")); err == nil {
		blob, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(secret)))
		if derr == nil {
			if plain, perr := w.unprotect(blob); perr == nil {
				var s secrets
				if json.Unmarshal(plain, &s) == nil {
					c.VMRestPassword, c.AlertWebhooks = s.VMRestPassword, s.AlertWebhooks
				} else {
					c.VMRestPassword = string(plain) // the first versions kept only the password
				}
			}
		}
	}
	return c, nil
}

// secrets is what config.secret holds, encrypted for this Windows user.
type secrets struct {
	VMRestPassword string   `json:"vmrestPassword,omitempty"`
	AlertWebhooks  []string `json:"alertWebhooks,omitempty"`
}

// Save keeps the vmrest password and the alert addresses encrypted for this Windows user, never in plain text.
func (w *winTask) Save(c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(w.root, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(w.Paths().Config, raw); err != nil {
		return err
	}
	secret := w.p("config.secret")
	if c.VMRestPassword == "" && len(c.AlertWebhooks) == 0 {
		return os.RemoveAll(secret)
	}
	plain, err := json.Marshal(secrets{c.VMRestPassword, c.AlertWebhooks})
	if err != nil {
		return err
	}
	blob, err := w.protect(plain)
	if err != nil {
		return i18n.Errorf("cannot encrypt the vmrest password: %w", err)
	}
	return writeAtomic(secret, []byte(base64.StdEncoding.EncodeToString(blob)))
}

func (w *winTask) Upgrade(binary string) error {
	if _, err := w.version(binary); err != nil {
		return i18n.Errorf("%s is not a runnable owohost program: %w", binary, err)
	}
	was, _ := w.running()
	if err := w.Stop(); err != nil {
		return err
	}
	return w.startAgain(was, replaceProgram(w.Paths().Binary, binary))
}

func (w *winTask) Rollback() error {
	if !fileExists(w.Paths().Binary + ".previous") {
		return update.ErrNoPrevious
	}
	was, _ := w.running()
	if err := w.Stop(); err != nil {
		return err
	}
	return w.startAgain(was, update.Rollback(w.Paths().Binary))
}

// startAgain starts a panel that was running before its program was changed, also when that failed.
func (w *winTask) startAgain(was bool, err error) error {
	if was {
		err = errors.Join(err, w.Start())
	}
	return err
}

// VMRestCommand runs vmrest as this Windows user, who owns the virtual machines.
func (w *winTask) VMRestCommand() (command, env []string, err error) {
	path := defaultVMRestPath
	if c, err := w.Load(); err == nil && c.VMRestPath != "" {
		path = c.VMRestPath
	}
	if _, err := os.Stat(path); err != nil {
		return nil, nil, i18n.Errorf("cannot find vmrest: %s", path)
	}
	return []string{path}, os.Environ(), nil
}

// RestartVMRest restarts the panel, and vmrest with it when this tool starts vmrest.
func (w *winTask) RestartVMRest() error {
	c, err := w.Load()
	if err != nil {
		return err
	}
	if err := w.Restart(); err != nil {
		return err
	}
	if !c.ManageVMRest {
		return i18n.Errorf("vmrest was not started by owohostctl: restart vmrest yourself to apply the new account")
	}
	return nil
}

// RunPanel is what the scheduled task starts: it keeps the panel running until it is stopped.
func (w *winTask) RunPanel(ctx context.Context) error {
	if running, pid := w.running(); running && pid != os.Getpid() {
		return i18n.Errorf("a supervisor is already running (process %d)", pid)
	}
	c, err := w.Load()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(w.p("run"), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(w.pidFile(), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		return err
	}
	defer os.Remove(w.pidFile())
	log := &RotatingWriter{Path: w.Paths().Logs, Max: logLimit}
	defer log.Close()
	env := []string{"OWOHOST_SUPERVISED=1"}
	if c.VMRestUser != "" {
		env = append(env, "OWOHOST_VMREST_USER="+c.VMRestUser, "OWOHOST_VMREST_PASSWORD="+c.VMRestPassword)
	}
	if c.Language != "" {
		env = append(env, "OWOHOST_LANG="+c.Language)
	}
	if len(c.AlertWebhooks) > 0 {
		env = append(env, "OWOHOST_ALERT_WEBHOOKS="+strings.Join(c.AlertWebhooks, " "))
	}
	if c.ManageVMRest {
		// The settings page may restart vmrest only when this supervisor brings it back.
		env = append(env, "OWOHOST_VMREST_MANAGED=1")
	}
	specs := []ChildSpec{{Name: "owohost", Exe: w.Paths().Binary, Args: c.Args(w.Paths().Data, true), Env: env, Dir: w.root}}
	if c.ManageVMRest {
		specs = append([]ChildSpec{{Name: "vmrest", Exe: c.VMRestPath, Dir: filepath.Dir(c.VMRestPath)}}, specs...)
	}
	(&Supervisor{
		Specs: specs, Start: w.start, Log: log,
		Min: 2 * time.Second, Max: time.Minute, Healthy: time.Minute,
		Now: time.Now,
		Sleep: func(ctx context.Context, d time.Duration) {
			select {
			case <-ctx.Done():
			case <-time.After(d):
			}
		},
	}).Run(ctx)
	return nil
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if from == to {
		return nil
	}
	tmp := to + ".new"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, to)
}

// tailFile prints the last lines of a file and, with follow, whatever is added until ctx ends.
func tailFile(ctx context.Context, path string, lines int, follow bool, out io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return i18n.Errorf("no log yet: %w", err)
	}
	defer f.Close()
	var ring []string
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 1<<20)
	for scan.Scan() {
		ring = append(ring, scan.Text())
		if len(ring) > lines {
			ring = ring[1:]
		}
	}
	for _, l := range ring {
		fmt.Fprintln(out, l)
	}
	if !follow {
		return nil
	}
	reader := bufio.NewReader(f)
	for {
		line, err := reader.ReadString('\n')
		if line != "" {
			fmt.Fprint(out, line)
		}
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(500 * time.Millisecond):
			}
		}
	}
}
