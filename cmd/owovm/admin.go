package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"os/user"
	"runtime"
	"strconv"
	"syscall"

	"owovm/internal/hostadmin/agent"
)

// DefaultAdminSocket is where the root helper listens and the panel looks for it.
const DefaultAdminSocket = "/run/owovm-admin/agent.sock"

// runAdminAgent is the root helper behind the host access pages: owovm-admin.service starts it.
func runAdminAgent(args []string) error {
	flags := flag.NewFlagSet("admin-agent", flag.ContinueOnError)
	socket := flags.String("socket", DefaultAdminSocket, "Unix socket to listen on")
	panelUser := flags.String("user", "", "the user the panel runs as; only it may connect")
	state := flags.String("state", "/var/lib/owovm-admin", "directory for the helper's records")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if runtime.GOOS != "linux" {
		return errors.New("admin-agent runs on Linux only")
	}
	if os.Geteuid() != 0 {
		return errors.New("admin-agent must run as root")
	}
	u, err := user.Lookup(*panelUser)
	if err != nil {
		return err
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	if err := os.MkdirAll(*state, 0o700); err != nil {
		return err
	}
	ln, err := agent.Listen(*socket, uid, gid)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	slog.Info("admin helper ready", "socket", *socket, "panelUser", u.Username)
	return agent.New(agent.DefaultPaths(*state), agent.Exec{}, u.Username).Serve(ctx, ln)
}
