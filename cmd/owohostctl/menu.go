package main

import (
	"context"
	"fmt"
	"owohost/internal/i18n"
	"strings"
)

type menuItem struct {
	key   string
	label string
	run   func(ctx context.Context) error
}

func (a *app) menu(ctx context.Context) error {
	items := []menuItem{
		{"1", i18n.T("Show status"), func(context.Context) error { return a.status() }},
		{"2", i18n.T("Start"), func(context.Context) error { return a.do(i18n.M("Start"), a.svc.Start) }},
		{"3", i18n.T("Stop"), func(context.Context) error { return a.do(i18n.M("Stop"), a.svc.Stop) }},
		{"4", i18n.T("Restart"), func(context.Context) error { return a.do(i18n.M("Restart"), a.svc.Restart) }},
		{"14", i18n.T("Start at boot: show or change"), func(context.Context) error {
			if err := a.autostart(nil); err != nil {
				return err
			}
			switch a.ask(i18n.T("on to enable, off to disable, Enter to keep"), "") {
			case "on":
				return a.autostart([]string{"on"})
			case "off":
				return a.autostart([]string{"off"})
			}
			return nil
		}},
		{"5", i18n.T("Show logs (last 100 lines)"), func(ctx context.Context) error { return a.logs(ctx, nil) }},
		{"6", i18n.T("Show configuration"), func(context.Context) error { return a.showConfig() }},
		{"7", i18n.T("Change configuration"), func(context.Context) error { return a.editConfig() }},
		{"9", i18n.T("Check and repair"), func(ctx context.Context) error { return a.doctor(ctx) }},
		{"15", i18n.T("Set up the vmrest account"), func(ctx context.Context) error { return a.vmrestSetup(ctx) }},
		{"10", i18n.T("Upgrade the program (from a local owohost file)"), func(context.Context) error {
			path := a.ask(i18n.T("Path of the new owohost program"), "")
			if path == "" {
				return nil
			}
			return a.do(i18n.M("Upgrade"), func() error { return a.svc.Upgrade(path) })
		}},
		{"11", i18n.T("Roll back to the program before the upgrade"), func(context.Context) error { return a.do(i18n.M("Roll back"), a.svc.Rollback) }},
		{"12", i18n.T("Install or reinstall"), func(context.Context) error { return a.install(nil) }},
		{"13", i18n.T("Uninstall"), func(context.Context) error { return a.uninstall(nil) }},
	}
	for {
		fmt.Fprintln(a.out, i18n.T("\nOwO! Host management"))
		for _, it := range items {
			fmt.Fprintf(a.out, " %2s) %s\n", it.key, it.label)
		}
		fmt.Fprintln(a.out, i18n.T("  0) Quit"))
		choice := strings.TrimSpace(a.ask(i18n.T("Choose"), ""))
		if choice == "0" || choice == "q" || choice == "" && ctx.Err() != nil {
			return nil
		}
		found := false
		for _, it := range items {
			if it.key == choice {
				found = true
				if err := it.run(ctx); err != nil {
					fmt.Fprintln(a.errOut, i18n.T("Error:"), err)
				}
			}
		}
		if !found {
			fmt.Fprintln(a.out, i18n.T("No such option."))
		}
	}
}

func (a *app) editConfig() error {
	if err := a.showConfig(); err != nil {
		return err
	}
	key := a.ask(i18n.T("Key to change (the leftmost names above; for protect and host use owohostctl config protect add)"), "")
	if key == "" {
		return nil
	}
	value := a.ask(i18n.T("New value"), "")
	return a.config([]string{"set", key, value})
}
