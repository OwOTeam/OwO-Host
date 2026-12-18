// Command owohostctl installs, starts, stops and configures the OwO! Host panel on Linux and Windows.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"owohost/internal/i18n"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"

	"owohost/internal/ctl"
	"owohost/internal/manual"
	"owohost/internal/vmrestaccount"
)

// app holds what every command needs, so tests can run them against a fake service.
type app struct {
	svc         ctl.Service
	in          io.Reader
	out, errOut io.Writer
	interactive bool
	probes      ctl.Probes
	updater     releaseUpdater // replaced in tests
	readSecret  func(prompt string) (string, error)
	// createVMRestAccount runs vmrest -C and answers it; replaced in tests.
	createVMRestAccount func(ctx context.Context, command, env []string, user, password string) error
	settle              time.Duration // pause while a repaired service comes up
}

func main() {
	i18n.SetDefault(i18n.Detect())
	a := &app{
		svc: ctl.NewService(), in: os.Stdin, out: os.Stdout, errOut: os.Stderr,
		interactive:         term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())),
		probes:              ctl.RealProbes(),
		createVMRestAccount: vmrestaccount.Create, settle: time.Second,
	}
	a.readSecret = a.terminalSecret
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := a.run(ctx, os.Args[1:]); err != nil {
		if errors.Is(err, errUsage) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, i18n.T("Error:"), err)
		os.Exit(1)
	}
}

var errUsage = i18n.Errorf("see owohostctl help for usage")

// help is the command-line manual, the same table the panel shows on its "CLI reference" page.
func help() string {
	var b strings.Builder
	b.WriteString(i18n.T("owohostctl: install, start, stop and manage the OwO! Host panel\n"))
	sections, settings := manual.Localized(i18n.Default())
	for _, section := range sections {
		if section.Program != "owohostctl" {
			continue
		}
		fmt.Fprintf(&b, "\n%s\n", section.Title)
		for _, c := range section.Commands {
			fmt.Fprintf(&b, "  %s\n      %s\n", c.Usage, c.Summary)
		}
	}
	b.WriteString(i18n.T("\nSettings (owohostctl config set <key> <value>)\n"))
	for _, s := range settings {
		fmt.Fprintf(&b, "  %-16s %s\n", s.Key, s.Summary)
	}
	b.WriteString(i18n.T("\nStopping or restarting the panel does not affect running VMs. Full descriptions and examples are on the panel's \"CLI reference\" page."))
	return b.String()
}

func (a *app) run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		if a.interactive {
			return a.menu(ctx)
		}
		fmt.Fprintln(a.out, help())
		return nil
	}
	rest := args[1:]
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprintln(a.out, help())
		return nil
	case "version":
		fmt.Fprintln(a.out, "owohostctl", version)
		return nil
	case "install":
		if err := a.migrate(filepath.Join(exeDir(), "owohost"+exeSuffix())); err != nil {
			return err
		}
		return a.install(rest)
	case "migrate":
		if len(rest) > 1 {
			return i18n.Errorf("%w: owohostctl migrate [owohost program]", errUsage)
		}
		binary := filepath.Join(exeDir(), "owohost"+exeSuffix())
		if len(rest) == 1 {
			binary = rest[0]
		}
		migrated, err := a.svc.Migrate(binary, a.out)
		if err == nil && !migrated {
			fmt.Fprintln(a.out, i18n.T("No old OwO! VM installation found; nothing to migrate."))
		}
		return err
	case "uninstall":
		return a.uninstall(rest)
	case "start":
		return a.do(i18n.M("Start"), a.svc.Start)
	case "stop":
		return a.do(i18n.M("Stop"), a.svc.Stop)
	case "restart":
		return a.do(i18n.M("Restart"), a.svc.Restart)
	case "autostart":
		return a.autostart(rest)
	case "autoapply":
		return a.autoApply(rest)
	case "admin":
		return a.admin(rest)
	case "services":
		return a.services(rest)
	case "update":
		return a.updateProgram(ctx, rest)
	case "status":
		return a.status()
	case "logs":
		return a.logs(ctx, rest)
	case "config":
		return a.config(rest)
	case "vmrest-setup":
		return a.vmrestSetup(ctx)
	case "upgrade":
		if len(rest) != 1 {
			return i18n.Errorf("%w: owohostctl upgrade <owohost program>", errUsage)
		}
		if err := a.migrate(rest[0]); err != nil {
			return err
		}
		if err := a.do(i18n.M("Upgrade"), func() error { return a.svc.Upgrade(rest[0]) }); err != nil {
			return err
		}
		if c, err := a.svc.Load(); err == nil {
			a.showAddress(i18n.T("Sign-in address:"), c)
		}
		return nil
	case "rollback":
		return a.do(i18n.M("Roll back"), a.svc.Rollback)
	case "doctor":
		return a.doctor(ctx)
	case "url":
		c, err := a.svc.Load()
		if err != nil {
			return err
		}
		u, err := a.entryURL(c)
		fmt.Fprintln(a.out, u)
		if err != nil {
			fmt.Fprintln(a.errOut, entryProblem(err))
		}
		return nil
	case "entry":
		return a.entry(rest)
	case "run-panel":
		return runPanel(ctx, a.svc, rest)
	}
	return i18n.Errorf("%w: unknown command %q", errUsage, args[0])
}

// version is set at build time like the panel's own.
var version = "dev"

// migrate moves an installation from before the rename to OwO! Host before install or upgrade.
func (a *app) migrate(binary string) error {
	_, err := a.svc.Migrate(binary, a.out)
	return err
}
