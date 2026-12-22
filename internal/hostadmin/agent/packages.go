package agent

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"owohost/internal/hostadmin"
)

// aptUnit is the start of the systemd unit names apt runs in, one for each apt-get command.
const aptUnit = "owohost-apt-"

// packageJob runs a job that uses apt, one at a time and without the lock of the other changes: a
// firewall change on trial must go back in time even while packages are being installed. It answers
// packagesBusy while another job runs, and when this one outlasts the wait or the helper is asked to
// stop; the job then finishes on its own.
func (a *Agent) packageJob(r *http.Request, job func(context.Context) error) error {
	busy := hostadmin.Fail(http.StatusConflict, "packagesBusy")
	if !a.packages.TryLock() {
		return busy
	}
	ctx := context.WithoutCancel(r.Context())
	var stopping <-chan struct{} // without systemd-run apt ends with the helper, so the helper waits
	if a.Run.Has("systemd-run") {
		stopping = a.stopping.Done()
		// One that an earlier run of the helper started.
		units, err := a.Run.Run(ctx, "", "systemctl", "list-units", "--plain", "--no-legend", "--state=active,activating,deactivating", aptUnit+"*")
		if err == nil && strings.TrimSpace(units) != "" {
			a.packages.Unlock()
			return busy
		}
	}
	done := make(chan error, 1)
	go func() {
		err := job(ctx)
		a.packages.Unlock()
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-r.Context().Done():
	case <-stopping:
	case <-time.After(a.packageWait):
	}
	return busy
}

// apt runs one apt-get command, args starting with its name. It runs in a systemd unit of its own,
// so restarting the helper, as every update does, cannot end dpkg halfway. Its output goes to a file:
// a pipe would break when the helper goes away. There is no time limit, for the same reason.
func (a *Agent) apt(ctx context.Context, code string, args ...string) error {
	if !a.Run.Has("systemd-run") {
		_, err := a.run(ctx, 0, "", code, "apt-get", args...)
		return err
	}
	log := filepath.Join(a.Paths.State, "apt.log")
	if err := removeFile(log); err != nil {
		return err
	}
	_, err := a.run(ctx, 0, "", code, "systemd-run", append([]string{
		"--quiet", "--wait", "--collect", "--unit=" + aptUnit + args[0],
		"--setenv=LC_ALL=C", "--setenv=DEBIAN_FRONTEND=noninteractive",
		"--property=StandardOutput=file:" + log,
		"--property=KillMode=process", "--property=TimeoutStopSec=900", // as apt's own daily upgrade
		"apt-get"}, args...)...)
	if e := hostadmin.AsError(err); e != nil {
		if out, _ := os.ReadFile(log); len(out) > 0 {
			e.Detail = tail(string(out))
		}
	}
	return err
}
