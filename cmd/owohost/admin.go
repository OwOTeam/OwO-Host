package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os/user"

	"owohost/internal/hostadmin/agent"
)

// runAdminAgent is the privileged helper behind the host access pages: owohost-admin.service starts
// it on Linux, the OwOHostAdmin service on Windows. Only the panel's user may reach its socket.
func runAdminAgent(args []string) error {
	flags := flag.NewFlagSet("admin-agent", flag.ContinueOnError)
	socket := flags.String("socket", DefaultAdminSocket, "Unix socket to listen on")
	panelUser := flags.String("user", "", "the user the panel runs as; only it may connect")
	state := flags.String("state", defaultAdminState, "directory for the helper's records")
	panelPort := flags.Int("panel-port", 8780, "the panel's port, kept open by the firewall")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *panelUser == "" {
		return errors.New("admin-agent needs -user")
	}
	u, err := user.Lookup(*panelUser)
	if err != nil {
		return err
	}
	if err := prepareAdminState(*state); err != nil {
		return err
	}
	ln, err := listenAdmin(*socket, u)
	if err != nil {
		return err
	}
	a := agent.New(agent.DefaultPaths(*state), agent.Exec{}, u.Username)
	a.PanelPort = *panelPort
	return runAdminService(func(ctx context.Context) error {
		a.RecoverFirewall(ctx)
		a.MigrateOldNames(ctx)
		slog.Info("admin helper ready", "socket", *socket, "panelUser", u.Username)
		return a.Serve(ctx, ln)
	})
}
