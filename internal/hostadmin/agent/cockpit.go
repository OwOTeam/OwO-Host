package agent

import (
	"context"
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
	err := a.packageJob(r, func(ctx context.Context) error {
		if !a.Run.Has("cockpit-bridge") {
			if err := a.aptInstall(ctx, cockpitPackages...); err != nil {
				return err
			}
		}
		_, err := a.run(ctx, time.Minute, "", "installFailed", "systemctl", "enable", "--now", "cockpit.socket")
		return err
	})
	return map[string]string{"result": "ok"}, err
}
