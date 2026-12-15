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
)

// DefaultAdminSocket is where the helper listens and the panel looks for it.
var DefaultAdminSocket = filepath.Join(os.Getenv("ProgramData"), "OwOHost", "admin", "agent.sock")

var defaultAdminState = filepath.Join(os.Getenv("ProgramData"), "OwOHost", "admin-state")

// protect gives a folder a fresh access list: SYSTEM and Administrators, plus extra entries.
// Nothing is inherited from the parent, so other users cannot reach what is inside.
func protect(dir, extra string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;GA;;;SY)(A;OICI;GA;;;BA)" + extra)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

func prepareAdminState(dir string) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("admin-agent must run as an administrator or as the OwOHostAdmin service")
	}
	return protect(dir, "")
}

// listenAdmin opens the socket in a folder only SYSTEM, Administrators and the panel's user may
// open. Windows has no peer credentials on Unix sockets, so the folder's access list is the check.
func listenAdmin(path string, u *user.User) (net.Listener, error) {
	if err := protect(filepath.Dir(path), "(A;OICI;GRGWGX;;;"+u.Uid+")"); err != nil {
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
