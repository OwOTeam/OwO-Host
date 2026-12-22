package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"owohost/internal/i18n"
	"time"

	"golang.org/x/term"

	"owohost/internal/ctl"
	"owohost/internal/vmrestaccount"
)

// vmrestService is the part of a service that runs vmrest as the user owning the virtual machines.
type vmrestService interface {
	VMRestCommand() (command, env []string, err error)
	RestartVMRest() error
}

// terminalSecret reads a password from the terminal without showing it.
func (a *app) terminalSecret(prompt string) (string, error) {
	fmt.Fprint(a.out, prompt)
	raw, err := term.ReadPassword(int(inFd(a)))
	fmt.Fprintln(a.out)
	return string(raw), err
}

// vmrestSetup creates the vmrest account and gives the same account to the panel, so the password
// is typed once and both sides always agree.
func (a *app) vmrestSetup(ctx context.Context) error {
	host, ok := a.svc.(vmrestService)
	if !ok {
		return i18n.Errorf("not supported on this system")
	}
	if !a.interactive {
		return i18n.Errorf("vmrest-setup must run in a terminal: it asks for the account and password")
	}
	c, err := a.svc.Load()
	if err != nil {
		return err
	}
	command, env, err := host.VMRestCommand()
	if err != nil {
		return err
	}
	saved := vmrestaccount.Open(a.svc.Paths().Data)
	current, _ := saved.Effective(c.VMRestUser, c.VMRestPassword)
	user, password, err := a.askVMRestAccount(current)
	if err != nil {
		return err
	}
	fmt.Fprintln(a.out, i18n.T("Setting up the vmrest account…"))
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := a.createVMRestAccount(ctx, command, env, user, password); err != nil {
		return i18n.Errorf("vmrest did not accept this account: %w", err)
	}
	c.VMRestUser, c.VMRestPassword = user, password
	if err := a.svc.Save(c); err != nil {
		return err
	}
	// An account given on the settings page would still win when this one is the same as before.
	if err := saved.Forget(); err != nil {
		return err
	}
	fmt.Fprintln(a.out, i18n.T("The vmrest account is set and handed to the panel."))
	if err := host.RestartVMRest(); err != nil {
		fmt.Fprintln(a.out, i18n.T("Note:"), err)
		return nil
	}
	fmt.Fprintln(a.out, i18n.T("vmrest and the panel were restarted; running VMs are not affected."))
	return nil
}

// askVMRestAccount asks until the account meets vmrest's rules, at most three times.
func (a *app) askVMRestAccount(current string) (user, password string, err error) {
	if current == "" {
		current = os.Getenv("SUDO_USER")
	}
	fmt.Fprintln(a.out, i18n.T("The vmrest password needs 8 to 12 characters with uppercase, lowercase, digits and symbols."))
	for range 3 {
		user = a.ask(i18n.T("vmrest account"), current)
		if password, err = a.readSecret(i18n.T("vmrest password: ")); err != nil {
			return "", "", err
		}
		again, err := a.readSecret(i18n.T("Enter it again: "))
		if err != nil {
			return "", "", err
		}
		switch err := vmrestaccount.Valid(user, password); {
		case password != again:
			fmt.Fprintln(a.out, i18n.T("The two passwords differ. Enter them again."))
		case errors.Is(err, vmrestaccount.ErrUsername):
			fmt.Fprintln(a.out, i18n.T("The account must be a single word without spaces. Enter it again."))
		case err != nil:
			fmt.Fprintln(a.out, i18n.T("The password does not meet vmrest's rules. Enter it again."))
		default:
			return user, password, nil
		}
	}
	return "", "", i18n.Errorf("no usable account and password were given; nothing was changed")
}

// completeVMRestAccount fills in the other half after one of the pair was set: the panel can only
// sign in with both, so saving one alone is refused.
func (a *app) completeVMRestAccount(c *ctl.Config, changed string) error {
	switch {
	case changed == "vmrest-user" && c.VMRestUser == "":
		c.VMRestPassword = "" // clearing the account clears its password
	case changed == "vmrest-user" && a.interactive:
		prompt := i18n.T("vmrest password: ")
		if c.VMRestPassword != "" {
			prompt = i18n.T("vmrest password (Enter to keep): ")
		}
		password, err := a.readSecret(prompt)
		if err != nil {
			return err
		}
		if password != "" {
			c.VMRestPassword = password
		}
	case changed == "vmrest-password" && c.VMRestUser == "" && a.interactive:
		c.VMRestUser = a.ask(i18n.T("vmrest account"), "")
	}
	if (c.VMRestUser == "") != (c.VMRestPassword == "") {
		return i18n.Errorf("set the vmrest account and password together: run owohostctl vmrest-setup in a terminal, or owohostctl config set vmrest-user <account> (it then asks for the password)")
	}
	return nil
}
