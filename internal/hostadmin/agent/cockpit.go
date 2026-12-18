package agent

import (
	"net/http"
	"time"

	"owohost/internal/hostadmin"
)

// cockpitPackages are installed without apt's recommendations: those pull in NetworkManager,
// which could take over the host's network configuration. packagekit is what does updates.
var cockpitPackages = []string{"cockpit", "cockpit-packagekit", "cockpit-storaged"}

func (a *Agent) cockpitState(*http.Request) (any, error) {
	return map[string]bool{"installed": a.Run.Has("cockpit-bridge"), "apt": a.Run.Has("apt-get")}, nil
}

// installCockpit installs Cockpit's web console and starts its socket. Already installed, it only
// makes sure the socket is on.
func (a *Agent) installCockpit(r *http.Request) (any, error) {
	if !a.Run.Has("cockpit-bridge") {
		if !a.Run.Has("apt-get") {
			return nil, hostadmin.Fail(http.StatusNotImplemented, "noApt")
		}
		if _, err := a.run(r.Context(), 5*time.Minute, "", "installFailed", "apt-get", "update"); err != nil {
			return nil, err
		}
		args := append([]string{"install", "-y", "--no-install-recommends"}, cockpitPackages...)
		if _, err := a.run(r.Context(), 10*time.Minute, "", "installFailed", "apt-get", args...); err != nil {
			return nil, err
		}
	}
	if _, err := a.run(r.Context(), time.Minute, "", "installFailed", "systemctl", "enable", "--now", "cockpit.socket"); err != nil {
		return nil, err
	}
	return map[string]string{"result": "ok"}, nil
}
