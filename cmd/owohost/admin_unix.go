//go:build !windows

package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/signal"
	"os/user"
	"runtime"
	"strconv"
	"syscall"

	"owohost/internal/hostadmin/agent"
)

// DefaultAdminSocket is where the helper listens and the panel looks for it.
var DefaultAdminSocket = "/run/owohost-admin/agent.sock"

const defaultAdminState = "/var/lib/owohost-admin"

func prepareAdminState(dir string) error {
	if runtime.GOOS != "linux" {
		return errors.New("admin-agent runs on Linux and Windows only")
	}
	if os.Geteuid() != 0 {
		return errors.New("admin-agent must run as root")
	}
	return os.MkdirAll(dir, 0o700)
}

// listenAdmin opens a socket owned by the panel's user; each connection is checked against it.
func listenAdmin(path string, u *user.User) (net.Listener, error) {
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	return agent.Listen(path, uid, gid)
}

func runAdminService(serve func(context.Context) error) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serve(ctx)
}
