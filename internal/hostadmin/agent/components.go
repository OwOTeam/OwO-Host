package agent

import (
	"context"
	"net/http"
	"slices"
	"time"

	"owohost/internal/hostadmin"
)

// component is a program a page needs, and the Debian packages that provide it. A page whose
// component is missing shows only how to install it.
type component struct {
	ID       string   `json:"id"`
	Programs []string `json:"-"`
	Packages []string `json:"packages"`
}

// components are the ones the helper can install. iptables comes with WireGuard for the gateway's
// forwarding and guard, qrencode for the configurations' QR codes. dnsmasq-base is the program
// alone; the package dnsmasq would also start a service of its own on port 53.
var components = []component{
	{ID: "wireguard", Programs: []string{"wg", "wg-quick"}, Packages: []string{"wireguard-tools", "iptables", "qrencode"}},
	{ID: "dnsmasq", Programs: []string{"dnsmasq"}, Packages: []string{"dnsmasq-base"}},
	{ID: "nftables", Programs: []string{"nft"}, Packages: []string{"nftables"}},
	{ID: "smartmontools", Programs: []string{"smartctl"}, Packages: []string{"smartmontools"}},
}

func (a *Agent) installed(c component) bool {
	return !slices.ContainsFunc(c.Programs, func(p string) bool { return !a.Run.Has(p) })
}

type componentView struct {
	component
	Installed bool `json:"installed"`
}

func (a *Agent) componentList(*http.Request) (any, error) {
	list := make([]componentView, len(components))
	for i, c := range components {
		list[i] = componentView{c, a.installed(c)}
	}
	return map[string]any{"apt": a.Run.Has("apt-get"), "components": list}, nil
}

// installComponent installs one component's packages. Already installed, it changes nothing.
func (a *Agent) installComponent(r *http.Request) (any, error) {
	i := slices.IndexFunc(components, func(c component) bool { return c.ID == r.PathValue("id") })
	if i < 0 {
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	if a.installed(components[i]) {
		return map[string]string{"result": "installed"}, nil
	}
	if err := a.aptInstall(r.Context(), components[i].Packages...); err != nil {
		return nil, err
	}
	return map[string]string{"result": "ok"}, nil
}

// aptInstall installs packages without apt's recommendations, which can pull in much more than
// asked for (NetworkManager with Cockpit).
func (a *Agent) aptInstall(ctx context.Context, packages ...string) error {
	if !a.Run.Has("apt-get") {
		return hostadmin.Fail(http.StatusNotImplemented, "noApt")
	}
	if _, err := a.run(ctx, 5*time.Minute, "", "installFailed", "apt-get", "update"); err != nil {
		return err
	}
	args := append([]string{"install", "-y", "--no-install-recommends"}, packages...)
	_, err := a.run(ctx, 10*time.Minute, "", "installFailed", "apt-get", args...)
	return err
}
