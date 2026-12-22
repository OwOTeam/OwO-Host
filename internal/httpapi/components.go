package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"owohost/internal/guide"
)

// component is a program some pages need. A missing one hides those pages, or shows only how to
// install it there.
type component struct {
	ID         string   `json:"id"`
	Installed  bool     `json:"installed"`
	CanInstall bool     `json:"canInstall"` // the helper can install it with apt
	Packages   []string `json:"packages"`
}

// RegisterComponents serves what is installed. VMware Workstation is checked here, and only when
// the panel reads VMware: it is never installed for the user, who must accept Broadcom's licence.
// The others come from the root helper, which installs them through the admin routes. Finding
// Workstation ends the accounts' choice to ignore that it is missing.
func RegisterComponents(mux *http.ServeMux, a *Admin, vmware func() bool, guides *guide.Store) {
	mux.HandleFunc("GET /api/v1/components", func(w http.ResponseWriter, r *http.Request) {
		list := []component{}
		if vmware != nil {
			installed := vmware()
			list = append(list, component{ID: "vmware", Installed: installed, Packages: []string{}})
			if installed {
				if err := guides.VMwareFound(); err != nil {
					slog.Error("turn the VMware reminder back on", "error", err)
				}
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		var helper struct {
			Apt        bool
			Components []component
		}
		// The helper is off, too old or on Windows: its pages say so themselves.
		if a.client.Get(ctx, "/components", &helper) == nil {
			for _, c := range helper.Components {
				c.CanInstall = helper.Apt && !c.Installed
				list = append(list, c)
			}
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "components": list})
	})
}
