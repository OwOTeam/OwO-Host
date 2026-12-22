package httpapi

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"owohost/internal/netcfg"
)

// Endpoint is an address WireGuard clients could dial to reach this host.
type Endpoint struct {
	Address   string `json:"address"`
	Public    bool   `json:"public"`
	Interface string `json:"interface,omitempty"` // the adapter it is on; "" for the router's
	// Router marks the router's public IPv4 address, found by asking the internet: clients reach
	// this host there only through a port mapping on the router.
	Router bool `json:"router,omitempty"`
}

// Endpoints finds what the WireGuard page offers as the address clients dial. Addresses on this
// host's adapters come first; without a public IPv4 address on them, the router's is asked for.
type Endpoints struct {
	Addresses func() []netcfg.Address
	Router4   func(ctx context.Context) (netip.Addr, error)
	Route4    func() string // the LAN IPv4 address the default route uses

	mu      sync.Mutex
	router  string
	checked time.Time
}

// routerTTL is how long the router's address is trusted before it is asked for again, and routerRetry
// how long after a try that found none.
const (
	routerTTL   = 10 * time.Minute
	routerRetry = 30 * time.Second
)

func (e *Endpoints) routerAddress(ctx context.Context) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	keep := routerTTL
	if e.router == "" {
		keep = routerRetry
	}
	if time.Since(e.checked) < keep {
		return e.router
	}
	// The answer is kept for others, so a page closed meanwhile must not spoil it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Second)
	defer cancel()
	e.router, e.checked = "", time.Now()
	if ip, err := e.Router4(ctx); err == nil {
		e.router = ip.String()
	}
	return e.router
}

// List is the choices in the order the page shows them, and the one to preselect: a public IPv4
// address, else the LAN IPv4 address. Public IPv6 addresses are offered but never preselected.
func (e *Endpoints) List(ctx context.Context) (choices []Endpoint, preselect string) {
	var public4, public6, lan []Endpoint
	for _, a := range e.Addresses() {
		ip := net.ParseIP(a.IP)
		switch {
		case ip == nil:
		case a.Public && ip.To4() != nil:
			public4 = append(public4, Endpoint{Address: a.IP, Public: true, Interface: a.Interface})
		case a.Public:
			public6 = append(public6, Endpoint{Address: a.IP, Public: true, Interface: a.Interface})
		case ip.To4() != nil:
			lan = append(lan, Endpoint{Address: a.IP, Interface: a.Interface})
		}
	}
	if len(public4) == 0 {
		if r := e.routerAddress(ctx); r != "" {
			public4 = append(public4, Endpoint{Address: r, Public: true, Router: true})
		}
	}
	choices = append(append(public4, public6...), lan...)
	switch {
	case len(public4) > 0:
		preselect = public4[0].Address
	case len(lan) > 0:
		preselect = lan[0].Address
		for _, l := range lan {
			if l.Address == e.Route4() {
				preselect = l.Address
			}
		}
	}
	return choices, preselect
}

// RegisterEndpoints serves the choices for WireGuard's endpoint.
func RegisterEndpoints(mux *http.ServeMux, e *Endpoints) {
	mux.HandleFunc("GET /api/v1/wireguard/endpoints", func(w http.ResponseWriter, r *http.Request) {
		choices, preselect := e.List(r.Context())
		if choices == nil {
			choices = []Endpoint{}
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "choices": choices, "default": preselect})
	})
}
