package agent

import (
	"net/http"
	"time"
)

// cockpitPackages: packagekit is what does updates. Without apt's recommendations, which would
// pull in NetworkManager and could take over the host's network configuration.
var cockpitPackages = []string{"cockpit", "cockpit-packagekit", "cockpit-storaged"}

func (a *Agent) cockpitState(*http.Request) (any, error) {
	return map[string]bool{"installed": a.Run.Has("cockpit-bridge"), "apt": a.Run.Has("apt-get")}, nil
}

// installCockpit installs Cockpit's web console and starts its socket. Already installed, it only
// makes sure the socket is on.
func (a *Agent) installCockpit(r *http.Request) (any, error) {
	if !a.Run.Has("cockpit-bridge") {
		if err := a.aptInstall(r.Context(), cockpitPackages...); err != nil {
			return nil, err
		}
	}
	if _, err := a.run(r.Context(), time.Minute, "", "installFailed", "systemctl", "enable", "--now", "cockpit.socket"); err != nil {
		return nil, err
	}
	return map[string]string{"result": "ok"}, nil
}
