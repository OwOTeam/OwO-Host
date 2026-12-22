package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"owohost/internal/i18n"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"owohost/internal/ctl"
)

func (a *app) do(verb i18n.Message, fn func() error) error {
	if err := fn(); err != nil {
		return err
	}
	fmt.Fprintln(a.out, i18n.T("%s: done.", verb))
	if verb.Format == "Stop" || verb.Format == "Restart" {
		fmt.Fprintln(a.out, i18n.T("Starting or stopping the panel does not affect running VMs."))
	}
	return nil
}

func yesNo(b bool, yes, no string) string {
	if b {
		return yes
	}
	return no
}

func (a *app) status() error {
	st, err := a.svc.State()
	if err != nil {
		return err
	}
	paths := a.svc.Paths()
	state := i18n.T("Not installed")
	switch {
	case st.Installed && st.Running:
		state = i18n.T("Running")
		if st.PID > 0 {
			state = i18n.T("%s (process %d)", state, st.PID)
		}
	case st.Installed:
		state = i18n.T("Stopped")
	}
	fmt.Fprint(a.out, i18n.T("Service   %s (%s)\nState     %s\nAt boot   %s\n", a.svc.Name(), "OwO! Host", state, yesNo(st.Enabled, i18n.T("yes"), i18n.T("no"))))
	if !st.Installed {
		fmt.Fprintln(a.out, i18n.T("\nNot installed yet. Run owohostctl install."))
		return nil
	}
	if v, err := a.probes.Version(paths.Binary); err == nil {
		fmt.Fprint(a.out, i18n.T("Program   %s (%s)\n", paths.Binary, v))
	} else {
		fmt.Fprint(a.out, i18n.T("Program   %s\n", paths.Binary))
	}
	fmt.Fprint(a.out, i18n.T("Data      %s\nConfig    %s\n", paths.Data, paths.Config))
	if c, err := a.svc.Load(); err == nil {
		h := a.probes.Health(c.URL())
		answer := i18n.T("not responding")
		if h.OK {
			answer = i18n.T("ok")
		}
		a.showAddress(i18n.T("Address  "), c)
		fmt.Fprint(a.out, i18n.T("Panel     %s\n", answer))
	} else {
		fmt.Fprint(a.out, i18n.T("Address   unknown: %v\n", err))
	}
	return nil
}

// autostart turns starting at boot on or off. Windows has no boot trigger without administrator
// rights, so the task starts when its user signs in.
func (a *app) autostart(args []string) error {
	if len(args) == 0 || args[0] == "status" {
		st, err := a.svc.State()
		if err != nil {
			return err
		}
		if !st.Installed {
			return i18n.Errorf("not installed yet; run owohostctl install")
		}
		fmt.Fprintln(a.out, i18n.T("Start at boot: %s", yesNo(st.Enabled, i18n.T("yes"), i18n.T("no"))))
		return nil
	}
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return i18n.Errorf("%w: owohostctl autostart on|off|status", errUsage)
	}
	on := args[0] == "on"
	if err := a.svc.SetAutostart(on); err != nil {
		return err
	}
	fmt.Fprintln(a.out, i18n.T("Set: start at boot %s.", yesNo(on, i18n.T("on"), i18n.T("off"))))
	if on && a.svc.Name() == i18n.T("Scheduled task") {
		fmt.Fprintln(a.out, i18n.T("On Windows the panel starts after you sign in. To run it from boot, set up automatic sign-in for this account."))
	}
	if !on {
		fmt.Fprintln(a.out, i18n.T("The panel keeps its current state; it just will not start at the next boot."))
	}
	return nil
}

func (a *app) logs(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("logs", flag.ContinueOnError)
	flags.SetOutput(a.errOut)
	n := flags.Int("n", 100, i18n.T("number of lines"))
	follow := flags.Bool("f", false, i18n.T("keep printing new log lines; end with Ctrl+C"))
	if err := flags.Parse(args); err != nil {
		return errUsage
	}
	return a.svc.Logs(ctx, *n, *follow, a.out)
}

// doctor checks the installation. In a terminal it offers to repair what it can, one thing at a
// time, and checks again after each repair; in a script it only reports.
func (a *app) doctor(ctx context.Context) error {
	checks, err := a.diagnose()
	if err != nil {
		return err
	}
	if c := findCheck(checks, "vmrest"); c.Repair == ctl.RepairVMRestRestart {
		// vmrest needs a few seconds to open its socket after it starts, as right after an install.
		fmt.Fprintln(a.out, i18n.T("vmrest does not answer yet; waiting a few seconds…"))
		if checks, err = a.diagnoseUntilOK(ctx, "vmrest"); err != nil {
			return err
		}
	}
	tried := map[ctl.Repair]bool{}
	for {
		a.printChecks(checks)
		name := a.offerRepair(ctx, checks, tried)
		if name == "" {
			break
		}
		fmt.Fprintln(a.out, i18n.T("\nChecking again:"))
		if checks, err = a.diagnoseUntilOK(ctx, name); err != nil {
			return err
		}
	}
	failed := 0
	for _, c := range checks {
		if c.Level == ctl.Fail {
			failed++
		}
	}
	if failed > 0 {
		return i18n.Errorf("%d item(s) need attention", failed)
	}
	return nil
}

func (a *app) diagnose() ([]ctl.Check, error) {
	cfg, err := a.svc.Load()
	if errors.Is(err, fs.ErrPermission) {
		return nil, err
	}
	if err != nil {
		cfg = ctl.DefaultConfig() // not installed: the checks say so
	}
	return ctl.Diagnose(a.svc, cfg, a.probes), nil
}

func (a *app) printChecks(checks []ctl.Check) {
	for _, c := range checks {
		mark := map[ctl.Level]string{ctl.OK: i18n.T("[ok]  "), ctl.Warn: i18n.T("[warn]"), ctl.Fail: i18n.T("[fail]"), ctl.Info: i18n.T("[info]")}[c.Level]
		fmt.Fprint(a.out, i18n.T("%s %s: %s\n", mark, c.Name, c.Detail))
		if c.Fix != "" && c.Level != ctl.OK {
			fmt.Fprint(a.out, i18n.T("       fix: %s\n", c.Fix))
		}
	}
}

// offerRepair asks about the first problem it can repair and has not tried yet. It returns the
// name of the check it repaired, or "" when there was nothing more to do.
func (a *app) offerRepair(ctx context.Context, checks []ctl.Check, tried map[ctl.Repair]bool) string {
	if !a.interactive {
		return ""
	}
	for _, c := range checks {
		if c.Level == ctl.OK || c.Repair == "" || tried[c.Repair] {
			continue
		}
		tried[c.Repair] = true
		if !a.confirm(i18n.T("\nRepair \"%s\" now", c.Name), true) {
			continue
		}
		if err := a.repair(ctx, c.Repair); err != nil {
			fmt.Fprintln(a.errOut, i18n.T("Repair failed:"), err)
			continue
		}
		return c.Name
	}
	return ""
}

func (a *app) repair(ctx context.Context, r ctl.Repair) error {
	switch r {
	case ctl.RepairStart:
		return a.do(i18n.M("Start"), a.svc.Start)
	case ctl.RepairRestart:
		return a.do(i18n.M("Restart"), a.svc.Restart)
	case ctl.RepairAutostart:
		return a.autostart([]string{"on"})
	case ctl.RepairLogin:
		login, ok := a.svc.(interface{ EnsureLogin() error })
		if !ok {
			return i18n.Errorf("this system has no sign-in service")
		}
		return a.do(i18n.M("Start sign-in service"), login.EnsureLogin)
	case ctl.RepairVMRestAccount:
		return a.vmrestSetup(ctx)
	case ctl.RepairVMRestRestart:
		host, ok := a.svc.(vmrestService)
		if !ok {
			return i18n.Errorf("not supported on this system")
		}
		return host.RestartVMRest()
	}
	return i18n.Errorf("unknown repair %q", r)
}

// diagnoseUntilOK gives a repaired service time to come up: vmrest needs a few seconds to open its
// socket, the panel a moment to listen.
func (a *app) diagnoseUntilOK(ctx context.Context, name string) ([]ctl.Check, error) {
	for wait := 0; ; wait++ {
		checks, err := a.diagnose()
		if err != nil || wait == 15 || findCheck(checks, name).Level == ctl.OK {
			return checks, err
		}
		select {
		case <-ctx.Done():
			return checks, nil
		case <-time.After(a.settle):
		}
	}
}

func findCheck(checks []ctl.Check, name string) ctl.Check {
	for _, c := range checks {
		if c.Name == name {
			return c
		}
	}
	return ctl.Check{}
}

type listFlag []string

func flagSet(flags *flag.FlagSet, name string) bool {
	set := false
	flags.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

// ask prints a question and returns the answer, or def for an empty line.
func (a *app) ask(question, def string) string {
	if !a.interactive {
		return def
	}
	if def != "" {
		fmt.Fprint(a.out, i18n.T("%s [%s]: ", question, def))
	} else {
		fmt.Fprint(a.out, i18n.T("%s: ", question))
	}
	var line strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := a.in.Read(buf)
		if n > 0 {
			if buf[0] == '\n' {
				break
			}
			if buf[0] != '\r' {
				line.WriteByte(buf[0])
			}
		}
		if err != nil {
			break
		}
	}
	if answer := strings.TrimSpace(line.String()); answer != "" {
		return answer
	}
	return def
}

func (a *app) confirm(question string, def bool) bool {
	d := "y"
	if !def {
		d = "n"
	}
	return strings.HasPrefix(strings.ToLower(a.ask(question+i18n.T(" (y/n)"), d)), "y")
}

func exeDir() string {
	exe, _ := os.Executable()
	return filepath.Dir(exe)
}

func (a *app) install(args []string) error {
	c := ctl.DefaultConfig()
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	flags.SetOutput(a.errOut)
	binary := flags.String("binary", filepath.Join(exeDir(), "owohost"+exeSuffix()), i18n.T("owohost program to install"))
	source := flags.String("source", "", i18n.T("vmware, or on Windows also mock or none"))
	endpoint := flags.String("endpoint", "", i18n.T("vmrest address"))
	listen := flags.String("listen", "", i18n.T("Loopback or LAN IPs to listen on, separated by commas, or auto (default: the LAN IPv4 address)"))
	port := flags.Int("port", 0, i18n.T("port"))
	manage := flags.Bool("manage-vmrest", false, i18n.T("Windows: let this tool start vmrest too"))
	vmUser := flags.String("vm-user", os.Getenv("SUDO_USER"), i18n.T("Linux: user the panel runs as, the one who owns the VMs"))
	noStart := flags.Bool("no-start", false, i18n.T("install only, do not start"))
	autostart := flags.Bool("autostart", true, i18n.T("start at boot (Windows: at sign-in); turn off with -autostart=false"))
	var protect, hosts, dirs listFlag
	flags.Var(&protect, "protect", i18n.T("VM that needs its name typed to confirm; repeatable"))
	flags.Var(&hosts, "host", i18n.T("extra domain name browsers may use; repeatable"))
	flags.Var(&dirs, "vm-dir", i18n.T("Linux: directory that holds VMs; repeatable"))
	if err := flags.Parse(args); err != nil {
		return errUsage
	}

	if old, err := a.svc.Load(); err == nil {
		c = old // reinstalling keeps what was set before
	}
	linux := runtime.GOOS == "linux"
	if *source != "" {
		c.Source = *source
	} else if linux {
		c.Source = "vmware" // the only one its service supports, with or without Workstation
	} else if c.Source == "none" || c.Source == "" {
		c.Source = a.ask(i18n.T("Data source (vmware connects to Workstation, mock simulates, none watches the host only)"), "vmware")
	}
	if linux && c.Source != "vmware" {
		return i18n.Errorf("the Linux service supports only the vmware data source, which also works without VMware Workstation")
	}
	workstation := a.probes.Workstation()
	if *endpoint != "" {
		c.Endpoint = *endpoint
	}
	if *listen != "" {
		c.Listen = *listen
	}
	if *port != 0 {
		c.Port = *port
	}
	if len(protect) > 0 {
		c.Protect = protect
	}
	if len(hosts) > 0 {
		c.Hosts = hosts
	}
	if c.Source == "vmware" && c.Endpoint == "" && runtime.GOOS == "windows" {
		c.Endpoint = "http://127.0.0.1:8697"
		if workstation {
			c.Endpoint = a.ask(i18n.T("vmrest address"), c.Endpoint)
		}
	}
	if c.Source == "vmware" && c.VMRestUser == "" {
		c.VMRestUser, c.VMRestPassword = ctl.Setting("VMREST_USER"), ctl.Setting("VMREST_PASSWORD")
	}
	if *manage {
		c.ManageVMRest = true
	}
	if c.ManageVMRest && !workstation && (c.VMRestPath == "" || a.probes.Stat(c.VMRestPath) != nil) {
		c.ManageVMRest = false
		fmt.Fprintln(a.out, i18n.T("vmrest is not there yet, so -manage-vmrest is left out. Give it again after installing Workstation."))
	}
	if len(c.Protect) == 0 && a.interactive && a.probes.Machines(c) {
		if name := a.ask(i18n.T("VM that needs its name typed before shutdown (may be empty; add later with config protect add)"), ""); name != "" {
			c.Protect = []string{name}
		}
	}
	was, _ := a.svc.State()
	keepOff := was.Installed && !was.Enabled && !flagSet(flags, "autostart")
	opt := ctl.InstallOptions{Config: c, Binary: *binary, VMUser: *vmUser, VMDirs: dirs, Start: !*noStart, NoAutostart: !*autostart || keepOff}
	if linux {
		// Reinstalling keeps the user and directories given before, unless new ones are given.
		if earlier, ok := a.svc.(interface {
			VMUser() string
			VMDirs() []string
		}); ok {
			if u := earlier.VMUser(); u != "" && !flagSet(flags, "vm-user") {
				opt.VMUser = u
			}
			if len(opt.VMDirs) == 0 {
				opt.VMDirs = earlier.VMDirs()
			}
		}
		if opt.VMUser == "" {
			opt.VMUser = a.ask(i18n.T("User the panel runs as (the one who owns the VMs)"), "")
		}
		if len(opt.VMDirs) == 0 && workstation {
			if d := a.ask(i18n.T("Directory that holds the VMs"), ""); d != "" {
				opt.VMDirs = []string{d}
			}
		}
	}
	if err := a.svc.Install(opt); err != nil {
		return err
	}
	fmt.Fprintln(a.out, i18n.T("Installation finished."))
	if was.Running {
		fmt.Fprintln(a.out, i18n.T("The panel was running, so it and the services it uses were restarted with the installed program. Running VMs were not affected."))
	}
	if keepOff {
		fmt.Fprintln(a.out, i18n.T("Start at boot stays off, as set before. Turn it on with owohostctl autostart on."))
	}
	if c.Source == "vmware" && !workstation {
		fmt.Fprintln(a.out, i18n.T("VMware Workstation is not installed, so the panel hides its VM pages. To add them later, install Workstation and run owohostctl install again."))
	}
	return a.afterInstall(c, opt.Start, !was.Installed)
}

// afterInstall starts the panel and shows its address. In a terminal it asks first. A script cannot
// answer: it gets a new installation started and a panel that was stopped before left alone.
func (a *app) afterInstall(c ctl.Config, start, isNew bool) error {
	if st, _ := a.svc.State(); start && st.Installed && !st.Running {
		if a.interactive && a.confirm(i18n.T("Start the panel now"), true) || !a.interactive && isNew {
			if err := a.svc.Start(); err != nil {
				return err
			}
		}
	}
	if st, _ := a.svc.State(); st.Running {
		time.Sleep(500 * time.Millisecond)
		if saved, err := a.svc.Load(); err == nil {
			c = saved // knows the data directory and the address picked there
		}
		fmt.Fprintln(a.out)
		a.showAddress(i18n.T("Panel address:"), c)
		fmt.Fprintln(a.out, i18n.T("Sign in with an account on this host: root with a password set, or a member of sudo (wheel); on Windows, a member of Administrators."))
	}
	return nil
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func (a *app) uninstall(args []string) error {
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	flags.SetOutput(a.errOut)
	purge := flags.Bool("purge", false, i18n.T("also delete records, notes and configuration"))
	yes := flags.Bool("yes", false, i18n.T("do not ask for confirmation"))
	if err := flags.Parse(args); err != nil {
		return errUsage
	}
	before, after := "", ""
	if s, ok := a.svc.(interface {
		UninstallNotes(purge bool) (before, after string)
	}); ok {
		before, after = s.UninstallNotes(*purge)
	}
	if before != "" {
		fmt.Fprintln(a.out, before)
	}
	if !*yes {
		question := i18n.T("Uninstall the panel (data is kept)")
		if *purge {
			question = i18n.T("Uninstall the panel and delete all data (sign-in entry, permission groups, operation history, notes)")
		}
		if !a.interactive || !a.confirm(i18n.T("%s. Are you sure", question), false) {
			return i18n.Errorf("cancelled; add -yes to run without a terminal")
		}
	}
	if err := a.svc.Uninstall(*purge); err != nil {
		return err
	}
	fmt.Fprintln(a.out, i18n.T("Uninstalled. Running VMs were not affected."))
	if after != "" {
		fmt.Fprintln(a.out, after)
	}
	return nil
}
