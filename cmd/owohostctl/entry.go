package main

import (
	"errors"
	"fmt"
	"os"
	"owohost/internal/i18n"
	"path/filepath"

	"owohost/internal/ctl"
	"owohost/internal/entry"
)

// entryURL is where a browser opens the panel: its address and the login entry.
func (a *app) entryURL(c ctl.Config) (string, error) {
	f, err := entry.Read(a.svc.Paths().Data)
	if err != nil || f.Path == "" {
		return c.URL(), err
	}
	return c.URL() + "/" + f.Path, nil
}

// entryProblem says, in a line, why the entry could not be read.
func entryProblem(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return i18n.T("The sign-in entry is created when the panel first starts; run owohostctl entry again after that")
	case errors.Is(err, os.ErrPermission):
		return i18n.T("reading the sign-in entry needs sudo: sudo owohostctl entry")
	}
	return i18n.T("cannot read the sign-in entry: %s", err)
}

// showAddress prints where to open the panel, with the entry when it can be read.
func (a *app) showAddress(label string, c ctl.Config) {
	u, err := a.entryURL(c)
	fmt.Fprintln(a.out, label, u)
	if err != nil {
		fmt.Fprintln(a.out, i18n.T("(%s)", entryProblem(err)))
	}
}

// entry shows or changes the login entry: the first path a browser must open.
func (a *app) entry(args []string) error {
	c, err := a.svc.Load()
	if err != nil {
		return err
	}
	dir := a.svc.Paths().Data
	var next string
	switch {
	case len(args) == 0:
		u, err := a.entryURL(c)
		if err != nil {
			return errors.New(entryProblem(err))
		}
		fmt.Fprintln(a.out, u)
		return nil
	case len(args) == 1 && args[0] == "reset":
		next = entry.Random()
	case len(args) == 2 && args[0] == "set":
		next = args[1]
	default:
		return i18n.Errorf("%w: owohostctl entry [reset | set <entry>]", errUsage)
	}
	if _, err := entry.Write(dir, next); err != nil {
		switch {
		case errors.Is(err, os.ErrPermission):
			return i18n.Errorf("changing the sign-in entry needs sudo")
		case errors.Is(err, entry.ErrInvalid):
			return i18n.Errorf("the entry needs 6 to 64 characters: letters, digits, - and _ only")
		case errors.Is(err, entry.ErrTaken):
			return i18n.Errorf("the panel uses this path itself; choose another")
		}
		return err
	}
	// Written as root, the file must still belong to the panel's user, like the folder it is in.
	if err := sameOwner(dir, filepath.Join(dir, entry.FileName)); err != nil {
		return err
	}
	if st, _ := a.svc.State(); st.Running {
		if err := a.svc.Restart(); err != nil {
			return err
		}
	}
	a.showAddress(i18n.T("New sign-in address:"), c)
	fmt.Fprintln(a.out, i18n.T("Everyone has to sign in again at the new address."))
	return nil
}
