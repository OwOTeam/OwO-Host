package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"

	"owohost/internal/adminfolder"
)

// DefaultAdminSocket is where the helper listens and the panel looks for it.
var DefaultAdminSocket = filepath.Join(os.Getenv("ProgramData"), "OwOHost", "admin", "agent.sock")

var defaultAdminState = filepath.Join(os.Getenv("ProgramData"), "OwOHost", "admin-state")

func prepareAdminState(dir string) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("admin-agent must run as an administrator or as the OwOHostAdmin service")
	}
	return adminfolder.Protect(dir, "")
}

// listenAdmin opens the socket in a folder only SYSTEM, Administrators and the panel's user may
// open. Windows has no peer credentials on Unix sockets, so the folder's access list is the check.
func listenAdmin(path string, u *user.User) (net.Listener, error) {
	if err := adminfolder.Protect(filepath.Dir(path), "(A;OICI;GRGWGX;;;"+u.Uid+")"); err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return net.Listen("unix", path)
}

// runAdminService runs under the service manager when started by it, else until Ctrl+C.
func runAdminService(serve func(context.Context) error) error {
	inService, err := svc.IsWindowsService()
	if err != nil || !inService {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return serve(ctx)
	}
	return svc.Run("OwOHostAdmin", adminHandler{serve})
}

type adminHandler struct{ serve func(context.Context) error }

func (h adminHandler) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.serve(ctx) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case err := <-done:
			cancel()
			if err != nil {
				slog.Error("admin helper", "error", err)
				return true, 1
			}
			return false, 0
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				<-done
				return false, 0
			}
		}
	}
}
