package agent

import (
	"net"
	"net/http"
	"net/netip"

	"owohost/internal/hostadmin"
)

// hostNetwork is a network one of this host's adapters is connected to.
type hostNetwork struct {
	device string
	prefix netip.Prefix
}

// hostNetworks lists them; tests replace it. Link-local networks are on every adapter and routed
// per adapter, so they never clash.
var hostNetworks = func() []hostNetwork {
	var out []hostNetwork
	devices, _ := net.Interfaces()
	for _, d := range devices {
		if d.Flags&net.FlagUp == 0 || d.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := d.Addrs()
		for _, one := range addrs {
			if p, err := netip.ParsePrefix(one.String()); err == nil && !p.Addr().IsLinkLocalUnicast() {
				out = append(out, hostNetwork{d.Name, p.Masked()})
			}
		}
	}
	return out
}

func networkTaken(n hostNetwork) error {
	return &hostadmin.Error{Status: http.StatusConflict, Code: "networkTaken", Detail: n.prefix.String() + ", " + n.device}
}

// tunnelNetworkFree refuses a tunnel network for the interface name that shares addresses with a
// network this host is connected to on another adapter.
func tunnelNetworkFree(name string, network netip.Prefix) error {
	for _, n := range hostNetworks() {
		if n.device != name && network.IsValid() && n.prefix.Overlaps(network) {
			return networkTaken(n)
		}
	}
	return nil
}

// routesFree refuses routes into the tunnel name that would take a connected network, or part of
// it, away from its adapter: a tunnel's route has no metric and beats the LAN's, which cuts the
// host off. A wider route is fine, the full tunnel's included, because the more specific LAN route
// still wins. Routes the tunnel already had are left alone.
func routesFree(name string, routes, had []netip.Prefix) error {
	known := map[netip.Prefix]bool{}
	for _, r := range had {
		known[r] = true
	}
	for _, r := range routes {
		for _, n := range hostNetworks() {
			if !known[r] && n.device != name && n.prefix.Overlaps(r) && r.Bits() >= n.prefix.Bits() {
				return networkTaken(n)
			}
		}
	}
	return nil
}
