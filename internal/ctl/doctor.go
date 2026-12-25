package ctl

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/user"
	"owohost/internal/i18n"
	"runtime"
	"strconv"
	"strings"
	"time"

	"owohost/internal/vmrestaccount"
	"owohost/internal/vmware"
)

type Level string

const (
	OK   Level = "ok"
	Info Level = "info" // worth knowing, nothing to do
	Warn Level = "warn"
	Fail Level = "fail"
)

// Repair names what owohostctl doctor can do about a check by itself; empty when it cannot.
type Repair string

const (
	RepairStart         Repair = "start"
	RepairRestart       Repair = "restart"
	RepairAutostart     Repair = "autostart"
	RepairLogin         Repair = "login"
	RepairVMRestAccount Repair = "vmrest-setup"
	RepairVMRestRestart Repair = "vmrest-restart"
)

type Check struct {
	Name   string
	Level  Level
	Detail string
	Fix    string
	Repair Repair
}

// Probes are the outside world the checks look at, replaceable in tests.
type Probes struct {
	Health  func(url string) Health
	Dial    func(address string) error
	Stat    func(path string) error
	Version func(binary string) (string, error)
	// VMRest signs in to vmrest the way the panel does: status is "" when it answered. owner is the
	// system user the panel runs as, "" for this one.
	VMRest func(endpoint, user, password, owner string) (status, cause string)
	// Workstation says whether VMware Workstation is installed.
	Workstation func() bool
}

func RealProbes() Probes {
	return Probes{
		Health: func(u string) Health { return Probe(u, 3*time.Second) },
		Dial: func(address string) error {
			c, err := net.DialTimeout("tcp", address, 2*time.Second)
			if err == nil {
				c.Close()
			}
			return err
		},
		Stat:    func(path string) error { _, err := os.Stat(path); return err },
		Version: binaryVersion,
		VMRest: func(endpoint, account, password, owner string) (string, string) {
			client, err := vmware.New(endpoint, account, password)
			if err != nil {
				return "invalid", err.Error()
			}
			if u, err := user.Lookup(owner); owner != "" && err == nil {
				if uid, err := strconv.Atoi(u.Uid); err == nil {
					client.Owner = uid
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return client.Check(ctx)
		},
		Workstation: func() bool {
			vmrest := "/usr/bin/vmrest"
			if runtime.GOOS == "windows" {
				vmrest = defaultVMRestPath
			}
			_, err := os.Stat(vmrest)
			return err == nil
		},
	}
}

// Machines reports whether there can be virtual machines: a VMware source without Workstation has none.
func (p Probes) Machines(c Config) bool {
	return c.Source != "none" && (c.Source != "vmware" || p.Workstation())
}

// Diagnose looks at one installation and says what is wrong and what to do about it.
func Diagnose(svc Service, cfg Config, p Probes) []Check {
	var out []Check
	add := func(name string, level Level, detail, fix string, repair Repair) {
		out = append(out, Check{name, level, detail, fix, repair})
	}
	paths := svc.Paths()

	if err := p.Stat(paths.Binary); err != nil {
		add(i18n.T("Program file"), Fail, i18n.T("%s does not exist", paths.Binary), i18n.T("Run owohostctl install"), "")
	} else if v, err := p.Version(paths.Binary); err != nil {
		add(i18n.T("Program file"), Warn, i18n.T("%s cannot report its version: %s", paths.Binary, err), i18n.T("Reinstall, or switch back to .previous"), "")
	} else {
		add(i18n.T("Program file"), OK, i18n.T("%s (%s)", paths.Binary, v), "", "")
	}

	state, err := svc.State()
	switch {
	case err != nil:
		add(i18n.T("Service"), Fail, i18n.T("cannot read the status: %s", err), "", "")
	case !state.Installed:
		add(i18n.T("Service"), Fail, i18n.T("not installed yet"), i18n.T("Run owohostctl install"), "")
	case !state.Running:
		add(i18n.T("Service"), Fail, i18n.T("installed but not running"), i18n.T("Run owohostctl start; if it still fails, check owohostctl logs"), RepairStart)
	case !state.Enabled:
		add(i18n.T("Service"), Warn, i18n.T("running but not started at boot"), i18n.T("Run owohostctl autostart on"), RepairAutostart)
	default:
		add(i18n.T("Service"), OK, i18n.T("running, starts at boot"), "", "")
	}

	health := p.Health(cfg.URL())
	switch {
	case health.OK:
		add(i18n.T("Panel response"), OK, cfg.URL(), "", "")
	case state.Running:
		add(i18n.T("Panel response"), Fail, i18n.T("the service is running but %s does not answer: %s", cfg.URL(), health.Err), i18n.T("Check owohostctl logs; make sure the port is free"), RepairRestart)
	default:
		if err := p.Dial(net.JoinHostPort(cfg.Address(), fmt.Sprint(cfg.ListenPort()))); err == nil {
			add(i18n.T("Panel response"), Warn, i18n.T("port %d is used by another program", cfg.Port), i18n.T("Use another port: owohostctl config set port 8781"), "")
		} else {
			add(i18n.T("Panel response"), Warn, i18n.T("the panel is not running, so there is no answer"), "", "")
		}
	}

	// On Linux the root helper checks passwords; without it nobody can sign in.
	if login, ok := svc.(interface{ LoginReady() bool }); ok && state.Installed {
		if login.LoginReady() {
			add(i18n.T("Sign-in service"), OK, i18n.T("running; sign in to the panel with an account on this host"), "", "")
		} else {
			add(i18n.T("Sign-in service"), Fail, i18n.T("owohost-admin is not running, so nobody can sign in to the panel"), i18n.T("Run sudo owohostctl doctor to repair it"), RepairLogin)
		}
	}

	if cfg.Source == "vmware" && !p.Workstation() {
		add("VMware", Info, i18n.T("Workstation is not installed. It is optional: the panel runs without its VM pages. To add them, download it from the Broadcom support portal, install it, then run owohostctl install again"), "", "")
	} else if cfg.Source == "vmware" {
		user, password := cfg.VMRestUser, cfg.VMRestPassword
		if cfg.DataDir != "" {
			// An account entered on the settings page wins, as it does in the panel.
			user, password = vmrestaccount.Open(cfg.DataDir).Effective(user, password)
		}
		owner := ""
		if host, ok := svc.(interface{ VMUser() string }); ok {
			owner = host.VMUser()
		}
		switch status, cause := p.VMRest(cfg.Endpoint, user, password, owner); {
		case status == "":
			add("vmrest", OK, i18n.T("can sign in to %[2]s with account %[1]s", user, cfg.Endpoint), "", "")
		case status == "unauthorized" && user == "":
			add("vmrest", Fail, i18n.T("the panel has no vmrest account yet and cannot see VMs"), i18n.T("Run owohostctl vmrest-setup"), RepairVMRestAccount)
		case status == "unauthorized":
			add("vmrest", Fail, i18n.T("vmrest does not accept account %s and its password", user), i18n.T("Run owohostctl vmrest-setup to set it again"), RepairVMRestAccount)
		case status == "offline":
			add("vmrest", Fail, i18n.T("cannot connect to %s: %s", cfg.Endpoint, cause), i18n.T("Make sure vmrest is running"), RepairVMRestRestart)
		default:
			add("vmrest", Fail, i18n.T("%s answered unexpectedly: %s", cfg.Endpoint, cause), i18n.T("Check owohostctl logs"), "")
		}
		if cfg.VMRun != "" {
			if err := p.Stat(cfg.VMRun); err != nil {
				add("vmrun", Warn, i18n.T("%s does not exist; restart will fail", cfg.VMRun), i18n.T("Set it with owohostctl config set vmrun <path>"), "")
			}
		}
	}
	if !p.Machines(cfg) {
		return out
	}
	if len(cfg.Protect) == 0 {
		add(i18n.T("Protected VMs"), Warn, i18n.T("none set; any VM can be shut down directly"), i18n.T("owohostctl config protect add \"name\""), "")
	} else {
		add(i18n.T("Protected VMs"), OK, strings.Join(cfg.Protect, i18n.T(", ")), "", "")
	}
	return out
}
