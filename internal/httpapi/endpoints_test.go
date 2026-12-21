package httpapi

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"owohost/internal/netcfg"
)

// The WireGuard endpoint defaults to a public IPv4 address: one on an adapter, else the router's.
// Public IPv6 addresses are offered but never preselected; without any public IPv4 address the
// LAN address the default route uses is preselected.
func TestEndpointChoices(t *testing.T) {
	addresses := []netcfg.Address{
		{IP: "192.168.0.15", Interface: "enp3s0"},
		{IP: "10.0.0.2", Interface: "docker0"},
		{IP: "fd00::15", Interface: "enp3s0"},
		{IP: "2001:db8::15", Interface: "enp3s0", Public: true},
	}
	asked := 0
	router := netip.MustParseAddr("203.0.113.7")
	e := &Endpoints{
		Addresses: func() []netcfg.Address { return addresses },
		Router4: func(context.Context) (netip.Addr, error) {
			asked++
			if !router.IsValid() {
				return router, errors.New("offline")
			}
			return router, nil
		},
		Route4: func() string { return "192.168.0.15" },
	}
	choices, preselect := e.List(context.Background())
	got := []string{}
	for _, c := range choices {
		got = append(got, c.Address)
	}
	if preselect != "203.0.113.7" || len(choices) != 4 || !choices[0].Router || got[1] != "2001:db8::15" || got[2] != "192.168.0.15" {
		t.Fatalf("%s %v", preselect, choices)
	}
	if e.List(context.Background()); asked != 1 {
		t.Fatalf("the router is asked again within its time: %d", asked)
	}

	// A public IPv4 address on an adapter wins, and the router is not asked.
	addresses = append(addresses, netcfg.Address{IP: "198.51.100.4", Interface: "wan0", Public: true})
	e.checked = e.checked.AddDate(0, 0, -1)
	if _, preselect := e.List(context.Background()); preselect != "198.51.100.4" || asked != 1 {
		t.Fatalf("%s, asked %d", preselect, asked)
	}

	// No public IPv4 anywhere: the LAN address of the default route, IPv6 offered but not chosen.
	addresses, router = addresses[:4], netip.Addr{}
	e.checked = e.checked.AddDate(0, 0, -1)
	choices, preselect = e.List(context.Background())
	if preselect != "192.168.0.15" || choices[0].Address != "2001:db8::15" {
		t.Fatalf("%s %v", preselect, choices)
	}
}
