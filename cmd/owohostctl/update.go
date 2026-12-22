package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"owohost/internal/i18n"
	"owohost/internal/services"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"owohost/internal/update"
)

// releaseUpdater is the part of update.Updater this command uses, so tests can replace it.
type releaseUpdater interface {
	Check(ctx context.Context) error
	Status() update.Status
	Install(ctx context.Context, tag string) (bool, error)
}

var failureText = map[string]i18n.Message{
	"offline":        i18n.M("cannot reach GitHub"),
	"rateLimited":    i18n.M("GitHub is limiting requests for now; try again later"),
	"noRelease":      i18n.M("the repository has no release yet"),
	"badSignature":   i18n.M("signature mismatch; installation refused and no file was changed"),
	"badChecksums":   i18n.M("the checksum list is unusable; installation refused"),
	"hashMismatch":   i18n.M("the download's hash does not match the signed list; installation refused"),
	"downloadFailed": i18n.M("download failed; no file was changed"),
	"untrustedUrl":   i18n.M("the download address is outside the allowed GitHub hosts; refused"),
	"badArchive":     i18n.M("the package content is not as expected; installation refused"),
	"verifyFailed":   i18n.M("the new program did not report the expected version; discarded, the old program is unchanged"),
	"notNewer":       i18n.M("this is not newer than the current version; refused"),
	"stale":          i18n.M("the latest version has changed; run again"),
	"blocked":        i18n.M("cannot update right now"),
	"noPrevious":     i18n.M("there is no earlier version to go back to"),
}

var blockedText = map[string]i18n.Message{
	"dev":         i18n.M("this is a development build without a version number; updates are announced, not installed"),
	"noKey":       i18n.M("this build has no release signing key, so it cannot update online"),
	"platform":    i18n.M("online update supports only the x64 builds for Windows and Linux"),
	"noAsset":     i18n.M("this release has no package for this system"),
	"noSignature": i18n.M("this release has no signature file; unsigned programs are not installed"),
	"disabled":    i18n.M("update checks are off"),
}

func explain(err error) error {
	var code update.Error
	if errors.As(err, &code) {
		if text, ok := failureText[string(code)]; ok {
			return errors.New(text.String())
		}
	}
	return err
}

func (a *app) rollback() error {
	return a.do(i18n.M("Roll back"), func() error { return explain(a.svc.Rollback()) })
}

// updateProgram checks GitHub, shows what is new and installs it after a confirmation. Run it
// with sudo on Linux: the password is asked for by sudo in your terminal, never by a web page.
func (a *app) updateProgram(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.SetOutput(a.errOut)
	yes := flags.Bool("yes", false, i18n.T("do not ask for confirmation"))
	if err := flags.Parse(args); err != nil {
		return errUsage
	}
	paths := a.svc.Paths()
	current, err := a.probes.Version(paths.Binary)
	if err != nil {
		return i18n.Errorf("cannot read the version of the installed program; is it installed? %w", err)
	}
	tag := strings.TrimPrefix(current, "owohost ")
	scratch, err := os.MkdirTemp("", "owohostctl-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	u, err := a.newUpdater(tag, scratch, paths.Binary)
	if err != nil {
		return err
	}
	fmt.Fprintln(a.out, i18n.T("Current version: %s", tag))
	fmt.Fprintln(a.out, i18n.T("Asking GitHub…"))
	if err := u.Check(ctx); err != nil {
		return explain(err)
	}
	st := u.Status()
	if st.Latest == nil {
		return i18n.Errorf("no release information was found")
	}
	if !st.Available {
		fmt.Fprintln(a.out, i18n.T("Already up to date (%s).", st.Latest.Tag))
		return nil
	}
	fmt.Fprint(a.out, i18n.T("Latest version: %s (%s)\n", st.Latest.Tag, st.Latest.Published.Local().Format("2006-01-02")))
	fmt.Fprintln(a.out, i18n.T("\nRelease notes:"))
	for _, line := range strings.Split(strings.TrimSpace(st.Latest.Notes), "\n") {
		fmt.Fprintln(a.out, "  "+line)
	}
	if st.Blocked != "" && st.Blocked != "noPassword" {
		return errors.New(blockedText[st.Blocked].String())
	}
	// Say so before downloading 20 MB that cannot be installed.
	if probe, err := os.CreateTemp(filepath.Dir(paths.Binary), ".owohostctl-write-test-*"); err != nil {
		return i18n.Errorf("no permission to overwrite %s; run with sudo: sudo owohostctl update", paths.Binary)
	} else {
		probe.Close()
		os.Remove(probe.Name())
	}
	if !*yes && (!a.interactive || !a.confirm(i18n.T("Download, verify the signature and update to %s. Are you sure", st.Latest.Tag), true)) {
		return i18n.Errorf("cancelled; add -yes to run without a terminal")
	}
	fmt.Fprintln(a.out, i18n.T("Downloading and verifying the signature…"))
	replaced, err := u.Install(ctx, st.Latest.Tag)
	if err != nil {
		return explain(err)
	}
	if !replaced {
		return i18n.Errorf("no permission to overwrite %s; run sudo owohostctl update", paths.Binary)
	}
	fmt.Fprintln(a.out, i18n.T("Program replaced; the old one is kept as %s.", paths.Binary+".previous"))
	if st, _ := a.svc.State(); st.Running {
		return a.do(i18n.M("Restart"), a.svc.RestartRunning)
	}
	if err := a.svc.RestartRunning(); err != nil { // the root helper runs without the panel too
		return err
	}
	fmt.Fprintln(a.out, i18n.T("The panel is not running; start it with owohostctl start."))
	return nil
}

// newUpdater builds the real updater. The current version is the installed program's, not this
// tool's, so a stale owohostctl cannot misjudge what is new.
func (a *app) newUpdater(current, dataDir, exe string) (releaseUpdater, error) {
	if a.updater != nil {
		return a.updater, nil
	}
	update.Version = current
	return update.New(update.Options{
		DataDir: dataDir, Exe: exe, Enabled: true,
		AutoApply: func() bool { return false },
		Interval:  time.Hour,
	}), nil
}

// autoApply switches the root helper that finishes a download started in the web page.
func (a *app) autoApply(args []string) error {
	s, ok := a.svc.(interface {
		SetAutoApply(bool) error
		AutoApplyEnabled() bool
	})
	if !ok {
		return i18n.Errorf("only the Linux systemd service needs this; on Windows the panel replaces its own program")
	}
	if len(args) == 0 || args[0] == "status" {
		fmt.Fprintln(a.out, i18n.T("Finish web updates without a password: %s", yesNo(s.AutoApplyEnabled(), i18n.T("on"), i18n.T("off"))))
		return nil
	}
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return i18n.Errorf("%w: owohostctl autoapply on|off|status", errUsage)
	}
	if err := s.SetAutoApply(args[0] == "on"); err != nil {
		return err
	}
	if args[0] == "on" {
		fmt.Fprintln(a.out, i18n.T("On. When you select \"Download and update\" in the panel, a root service verifies the signature and installs it without a password."))
	} else {
		fmt.Fprintln(a.out, i18n.T("Off. An update in the panel is downloaded and verified, then you get a command to run with sudo."))
	}
	return nil
}

// admin switches the privileged helper behind the panel's host access pages: WireGuard, accounts,
// SSH and the firewall on Linux, the firewall on Windows.
func (a *app) admin(args []string) error {
	s, ok := a.svc.(interface {
		SetAdmin(bool) error
		AdminEnabled() bool
	})
	if !ok {
		return i18n.Errorf("host access management is not supported on this system")
	}
	if len(args) == 0 || args[0] == "status" {
		fmt.Fprintln(a.out, i18n.T("Host management: %s", yesNo(s.AdminEnabled(), i18n.T("on"), i18n.T("off"))))
		return nil
	}
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return i18n.Errorf("%w: owohostctl admin on|off|status", errUsage)
	}
	if err := s.SetAdmin(args[0] == "on"); err != nil {
		return err
	}
	if args[0] == "on" {
		fmt.Fprintln(a.out, i18n.T("On. The panel's \"Host access\" pages can now change this host (Linux: WireGuard, users, SSH, firewall and USB storage; Windows: firewall); each change asks for your password again."))
	} else {
		fmt.Fprintln(a.out, i18n.T("Off. The panel can no longer change this host; changes already made stay, and sign-in is not affected."))
	}
	return nil
}

// services keeps the list of system services the panel may start and stop. Only root can change it,
// so a panel that was broken into cannot widen its own reach.
func (a *app) services(args []string) error {
	s, ok := a.svc.(interface {
		AllowedServices() ([]string, error)
		SetAllowedServices([]string) error
	})
	if !ok {
		return i18n.Errorf("service management is not supported on this system")
	}
	names, err := s.AllowedServices()
	if errors.Is(err, os.ErrPermission) {
		return i18n.Errorf("no permission to read the list; use sudo on Linux or an administrator terminal on Windows")
	}
	if err != nil {
		return err
	}
	switch {
	case len(args) == 0 || (args[0] == "list" && len(args) == 1):
		if len(names) == 0 {
			fmt.Fprintln(a.out, i18n.T("The list is empty, so the panel can only view services. Run owohostctl services add <service> to let it start and stop one."))
			return nil
		}
		fmt.Fprintln(a.out, strings.Join(names, "\n"))
		return nil
	case len(args) != 2 || (args[0] != "add" && args[0] != "rm"):
		return i18n.Errorf("%w: owohostctl services list|add <service>|rm <service>", errUsage)
	}
	name, err := services.Name(args[1], runtime.GOOS)
	if err != nil {
		return i18n.Errorf("%q cannot be listed: the name is invalid or it is one of the panel's own services", args[1])
	}
	if args[0] == "add" {
		names = append(names, name)
	} else if i := slices.Index(names, name); i >= 0 {
		names = slices.Delete(names, i, i+1)
	} else {
		return i18n.Errorf("%s is not on the list", name)
	}
	if err := s.SetAllowedServices(names); err != nil {
		return err
	}
	fmt.Fprintln(a.out, name, yesNo(args[0] == "add", i18n.T("added to the list; the panel can now start, stop and restart it."), i18n.T("removed from the list; the panel can only view it.")))
	return nil
}
