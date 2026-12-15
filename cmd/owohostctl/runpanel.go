package main

import (
	"context"
	"errors"
	"flag"

	"owohost/internal/ctl"
)

// runPanel is what the Windows scheduled task starts. Linux uses systemd instead.
// root is passed by the task, so it still finds its files if the profile path ever differs.
func runPanel(ctx context.Context, svc ctl.Service, args []string) error {
	flags := flag.NewFlagSet("run-panel", flag.ContinueOnError)
	root := flags.String("root", "", "installation directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *root != "" {
		svc = ctl.NewServiceAt(*root)
	}
	if s, ok := svc.(interface{ RunPanel(context.Context) error }); ok {
		return s.RunPanel(ctx)
	}
	return errors.New("run-panel 只在 Windows 上使用；Linux 由 systemd 运行面板")
}
