package agent

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"owohost/internal/peercred"
)

// Listen opens the socket for the panel's user only: the file belongs to that user with mode 0600,
// and every connection is checked again against the peer's credentials.
func Listen(path string, uid, gid int) (net.Listener, error) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	if err := os.Chown(path, uid, gid); err != nil {
		ln.Close()
		return nil, err
	}
	return &peerListener{Listener: ln, allow: func(peer int) bool { return peer == uid || peer == 0 }}, nil
}

// peerListener drops connections from anyone other than the allowed users.
type peerListener struct {
	net.Listener
	allow func(uid int) bool
}

func (l *peerListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		uid, err := peercred.UID(c)
		if err == nil && l.allow(uid) {
			return c, nil
		}
		slog.Warn("refused a connection to the admin socket", "uid", uid, "error", err)
		c.Close()
	}
}

// stopWait is how long a running change may take to finish when the helper is stopped. It stays
// below the unit's TimeoutStopSec.
const stopWait = 80 * time.Second

// Serve answers on ln until ctx ends, then waits for the changes that are still running.
func (a *Agent) Serve(ctx context.Context, ln net.Listener) error {
	a.stopping = ctx
	srv := http.Server{Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), stopWait)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			slog.Warn("stopping while a request is still running", "error", err)
		}
	}()
	err := srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		<-stopped // Serve returns as soon as Shutdown starts
		return nil
	}
	return err
}
