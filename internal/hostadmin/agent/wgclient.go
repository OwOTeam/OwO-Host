package agent

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"owohost/internal/hostadmin"
)

// Client tunnels connect this host to someone else's WireGuard server. They share /etc/wireguard
// and wg-quick@ with the interfaces this host serves; the helper's records tell them apart.

// handshakeWait is how long connecting a full tunnel waits for the server's answer before it
// disconnects again, so a dead server does not take the host's internet with it.
var (
	handshakeWait = 20 * time.Second
	handshakePoll = time.Second
)

type clientPeerView struct {
	PublicKey       string   `json:"publicKey"`
	Endpoint        string   `json:"endpoint"`
	AllowedIPs      []string `json:"allowedIps"`
	Keepalive       int      `json:"keepalive"`
	HasPresharedKey bool     `json:"hasPresharedKey"`
}

type clientView struct {
	Name       string                `json:"name"`
	Managed    bool                  `json:"managed"` // imported or created in the panel, so it can be changed
	Problem    *hostadmin.Error      `json:"problem,omitempty"`
	Addresses  []string              `json:"addresses"`
	DNS        []string              `json:"dns"`
	MTU        int                   `json:"mtu,omitempty"`
	ListenPort int                   `json:"listenPort,omitempty"`
	PublicKey  string                `json:"publicKey,omitempty"` // this host's, for the server's administrator
	Peer       *clientPeerView       `json:"peer"`
	FullTunnel bool                  `json:"fullTunnel"`
	Active     bool                  `json:"active"`
	Enabled    bool                  `json:"enabled"`
	Status     *hostadmin.PeerStatus `json:"status"` // the live connection while it is up
	Created    *time.Time            `json:"created,omitempty"`
}

func newClientView(c hostadmin.ClientTunnel, managed bool) clientView {
	v := clientView{
		Name: c.Name, Managed: managed, Addresses: strs(c.Addresses), DNS: append([]string{}, c.DNS...), MTU: c.MTU, ListenPort: c.ListenPort,
		PublicKey: c.PublicKey(), FullTunnel: c.FullTunnel(),
		Peer: &clientPeerView{PublicKey: c.Peer.PublicKey, Endpoint: c.Peer.Endpoint, AllowedIPs: strs(c.Peer.AllowedIPs), Keepalive: c.Peer.Keepalive, HasPresharedKey: c.Peer.PresharedKey != ""},
	}
	if !c.Created.IsZero() {
		created := c.Created
		v.Created = &created
	}
	return v
}

func clientRecord(name string) string { return filepath.Join("wireguard-clients", name+".json") }

func (a *Agent) clientNames() []string {
	files, _ := filepath.Glob(filepath.Join(a.Paths.State, "wireguard-clients", "*.json"))
	names := make([]string, len(files))
	for n, f := range files {
		names[n] = strings.TrimSuffix(filepath.Base(f), ".json")
	}
	return names
}

func (a *Agent) loadClient(name string) (hostadmin.ClientTunnel, error) {
	var c hostadmin.ClientTunnel
	if !hostadmin.ValidInterface(name) || !slices.Contains(a.clientNames(), name) {
		return c, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	return c, a.loadJSON(clientRecord(name), &c)
}

// isClient says whether a wg-quick file belongs on the client side of the page: recorded as one, or
// written by hand the way a client's file looks.
func (a *Agent) isClient(name string) bool {
	if slices.Contains(a.clientNames(), name) {
		return true
	}
	text, err := os.ReadFile(a.confPath(name))
	return err == nil && hostadmin.LooksLikeClient(string(text))
}

// clients lists the client tunnels with their live state. A hand-written one is parsed the way an
// import would be; what stops it from being taken over is reported as its problem.
func (a *Agent) clients(ctx context.Context) []clientView {
	list := []clientView{}
	for _, name := range a.clientNames() {
		c, err := a.loadClient(name)
		if err != nil {
			slog.Warn("wireguard client record unreadable", "tunnel", name, "error", err)
			continue
		}
		list = append(list, newClientView(c, true))
	}
	confs, _ := filepath.Glob(filepath.Join(a.Paths.WireGuard, "*.conf"))
	for _, path := range confs {
		name := strings.TrimSuffix(filepath.Base(path), ".conf")
		text, err := os.ReadFile(path)
		if !hostadmin.ValidInterface(name) || err != nil || slices.ContainsFunc(list, func(v clientView) bool { return v.Name == name }) || !hostadmin.LooksLikeClient(string(text)) {
			continue
		}
		c, err := hostadmin.ParseClientConfig(string(text))
		c.Name = name
		v := newClientView(c, false)
		if err != nil {
			v = clientView{Name: name, Addresses: []string{}, DNS: []string{}, Problem: hostadmin.AsError(err)}
		}
		list = append(list, v)
	}
	for n := range list {
		v := &list[n]
		v.Active = a.systemctl(ctx, "is-active", unit(v.Name)) == "active"
		v.Enabled = a.systemctl(ctx, "is-enabled", unit(v.Name)) == "enabled"
		if v.Active {
			out, _ := a.Run.Run(ctx, "", "wg", "show", v.Name, "dump")
			if live := hostadmin.ParseDump(out); len(live) > 0 {
				v.Status = &live[0]
			}
		}
	}
	return list
}

// writeClient saves the record and writes the wg-quick file, keeping the old file in the backups.
func (a *Agent) writeClient(c hostadmin.ClientTunnel) error {
	config, err := c.Config()
	if err != nil {
		return err
	}
	if current, err := os.ReadFile(a.confPath(c.Name)); err == nil {
		if err := a.backup(c.Name, current); err != nil {
			return err
		}
	}
	if err := a.saveJSON(clientRecord(c.Name), c); err != nil {
		return err
	}
	return writeFile(a.confPath(c.Name), []byte(config), 0o600)
}

func (a *Agent) newClientName(name string) error {
	if !hostadmin.ValidNewInterface(name) {
		return hostadmin.Fail(http.StatusBadRequest, "name")
	}
	if _, err := os.Stat(a.confPath(name)); err == nil {
		return hostadmin.Fail(http.StatusConflict, "exists")
	}
	return nil
}

// clientRoutes is everything a tunnel routes to itself once it is up: its own networks and the ones
// behind the server.
func clientRoutes(c hostadmin.ClientTunnel) []netip.Prefix {
	out := slices.Clone(c.Peer.AllowedIPs)
	for _, a := range c.Addresses {
		out = append(out, a.Masked())
	}
	return out
}

// createClient makes a tunnel from the form; without a private key it generates one, whose public
// half the answer carries for the server's administrator.
func (a *Agent) createClient(r *http.Request) (any, error) {
	if err := a.requireWireGuard(); err != nil {
		return nil, err
	}
	var body struct {
		Name string
		hostadmin.ClientSettings
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if err := a.newClientName(body.Name); err != nil {
		return nil, err
	}
	c := hostadmin.ClientTunnel{Name: body.Name, Created: a.Now().UTC()}
	if err := body.Apply(&c); err != nil {
		return nil, err
	}
	if err := routesFree(c.Name, clientRoutes(c), nil); err != nil {
		return nil, err
	}
	if err := a.writeClient(c); err != nil {
		return nil, err
	}
	return map[string]string{"name": c.Name, "publicKey": c.PublicKey()}, nil
}

// importClient takes a client file as a WireGuard app or server exports it.
func (a *Agent) importClient(r *http.Request) (any, error) {
	if err := a.requireWireGuard(); err != nil {
		return nil, err
	}
	var body struct{ Name, Config string }
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if err := a.newClientName(body.Name); err != nil {
		return nil, err
	}
	c, err := hostadmin.ParseClientConfig(body.Config)
	if err != nil {
		return nil, err
	}
	c.Name, c.Created = body.Name, a.Now().UTC()
	if err := routesFree(c.Name, clientRoutes(c), nil); err != nil {
		return nil, err
	}
	if err := a.writeClient(c); err != nil {
		return nil, err
	}
	return map[string]string{"name": c.Name, "publicKey": c.PublicKey()}, nil
}

// adoptClient takes over a client file written by hand. Its settings are read as an import would
// read them, so a file with PostUp and the like is refused.
func (a *Agent) adoptClient(r *http.Request) (any, error) {
	name := r.PathValue("name")
	if !hostadmin.ValidInterface(name) || slices.Contains(a.clientNames(), name) {
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	text, err := os.ReadFile(a.confPath(name))
	if err != nil {
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	c, err := hostadmin.ParseClientConfig(string(text))
	if err != nil {
		return nil, err
	}
	c.Name, c.Created = name, a.Now().UTC()
	// The same settings: a running tunnel carries on as it is.
	if err := a.writeClient(c); err != nil {
		return nil, err
	}
	return map[string]string{"name": c.Name}, nil
}

// updateClient changes a tunnel's settings; a connected tunnel restarts to take them.
func (a *Agent) updateClient(r *http.Request) (any, error) {
	c, err := a.loadClient(r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	var body hostadmin.ClientSettings
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if body.PublicKey != c.Peer.PublicKey {
		c.Peer.PresharedKey = "" // it belonged to the old server
	}
	had := clientRoutes(c)
	if err := body.Apply(&c); err != nil {
		return nil, err
	}
	if err := routesFree(c.Name, clientRoutes(c), had); err != nil {
		return nil, err
	}
	if err := a.writeClient(c); err != nil {
		return nil, err
	}
	if a.systemctl(r.Context(), "is-active", unit(c.Name)) == "active" {
		return map[string]string{"name": c.Name}, a.connect(r.Context(), c, "restart")
	}
	return map[string]string{"name": c.Name}, nil
}

func (a *Agent) deleteClient(r *http.Request) (any, error) {
	c, err := a.loadClient(r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	if _, err := a.run(r.Context(), time.Minute, "", "stopFailed", "systemctl", "disable", "--now", unit(c.Name)); err != nil {
		return nil, err
	}
	if current, err := os.ReadFile(a.confPath(c.Name)); err == nil {
		if err := a.backup(c.Name, current); err != nil {
			return nil, err
		}
	}
	for _, p := range []string{a.confPath(c.Name), filepath.Join(a.Paths.State, clientRecord(c.Name))} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return map[string]string{"name": c.Name}, nil
}

// clientService connects, disconnects or sets autostart. A hand-written tunnel can do this too.
func (a *Agent) clientService(r *http.Request) (any, error) {
	name := r.PathValue("name")
	var body struct{ Action string }
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"start", "stop", "enable", "disable"}, body.Action) {
		return nil, hostadmin.Fail(http.StatusBadRequest, "invalid")
	}
	if !hostadmin.ValidInterface(name) || !a.isClient(name) {
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	if body.Action == "start" {
		c, err := a.loadClient(name)
		if err != nil { // hand-written: read what it is, for the full-tunnel check
			text, _ := os.ReadFile(a.confPath(name))
			c, _ = hostadmin.ParseClientConfig(string(text))
			c.Name = name
		}
		return map[string]string{"name": name}, a.connect(r.Context(), c, "start")
	}
	if _, err := a.run(r.Context(), time.Minute, "", "serviceFailed", "systemctl", body.Action, unit(name)); err != nil {
		return nil, err
	}
	return map[string]string{"name": name}, nil
}

// connect starts (or restarts) a tunnel. A full tunnel must hear from its server within
// handshakeWait, else it is stopped again and the call fails with noHandshake: until then every
// packet of the host to the internet goes into it.
func (a *Agent) connect(ctx context.Context, c hostadmin.ClientTunnel, action string) error {
	if _, err := a.run(ctx, time.Minute, "", "startFailed", "systemctl", action, unit(c.Name)); err != nil {
		return err
	}
	if !c.FullTunnel() || c.Peer.PublicKey == "" {
		return nil
	}
	// WireGuard only says hello when it has something to send; a keepalive makes it do so now.
	keepalive := func(value string) {
		if _, err := a.run(ctx, 10*time.Second, "", "syncFailed", "wg", "set", c.Name, "peer", c.Peer.PublicKey, "persistent-keepalive", value); err != nil {
			slog.Warn("wireguard client keepalive", "tunnel", c.Name, "error", err)
		}
	}
	if c.Peer.Keepalive == 0 {
		keepalive("25")
	}
	for deadline := time.Now().Add(handshakeWait); ; {
		if a.handshaken(ctx, c) {
			if c.Peer.Keepalive == 0 {
				keepalive("off")
			}
			return nil
		}
		if !time.Now().Before(deadline) || ctx.Err() != nil {
			break
		}
		time.Sleep(handshakePoll)
	}
	// No answer: take the tunnel down again. If that fails it is still up, and the page says so.
	if _, err := a.run(context.WithoutCancel(ctx), time.Minute, "", "noHandshakeStillUp", "systemctl", "stop", unit(c.Name)); err != nil {
		return err
	}
	return &hostadmin.Error{Status: http.StatusBadGateway, Code: "noHandshake", Detail: c.Peer.Endpoint}
}

func (a *Agent) handshaken(ctx context.Context, c hostadmin.ClientTunnel) bool {
	out, _ := a.Run.Run(ctx, "", "wg", "show", c.Name, "latest-handshakes")
	for _, line := range strings.Split(out, "\n") {
		key, at, _ := strings.Cut(strings.TrimSpace(line), "\t")
		if sec, _ := strconv.ParseInt(at, 10, 64); key == c.Peer.PublicKey && sec > 0 {
			return true
		}
	}
	return false
}

// diagnoseClient checks what a client tunnel needs: running, a server name that resolves, a
// recent handshake and resolvconf when it sets DNS; then the unit's last log lines.
func (a *Agent) diagnoseClient(r *http.Request) (any, error) {
	name := r.PathValue("name")
	if !hostadmin.ValidInterface(name) || !a.isClient(name) {
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	ctx := r.Context()
	c, err := a.loadClient(name)
	if err != nil {
		text, _ := os.ReadFile(a.confPath(name))
		c, _ = hostadmin.ParseClientConfig(string(text))
		c.Name = name
	}
	active := a.systemctl(ctx, "is-active", unit(name)) == "active"
	checks := []check{{ID: "running", OK: active}}
	if host, _, err := net.SplitHostPort(c.Peer.Endpoint); err == nil {
		lookup, cancel := context.WithTimeout(ctx, 3*time.Second)
		addrs, err := net.DefaultResolver.LookupHost(lookup, host)
		cancel()
		checks = append(checks, check{ID: "endpoint", OK: err == nil && len(addrs) > 0, Detail: strings.Join(addrs, ", ")})
	}
	if active {
		out, _ := a.Run.Run(ctx, "", "wg", "show", name, "dump")
		recent := false
		if live := hostadmin.ParseDump(out); len(live) > 0 && live[0].LastHandshake != nil {
			recent = a.Now().Sub(*live[0].LastHandshake) < 3*time.Minute
		}
		checks = append(checks, check{ID: "handshake", OK: recent})
	}
	if len(c.DNS) > 0 {
		checks = append(checks, check{ID: "resolvconf", OK: a.Run.Has("resolvconf")})
	}
	logs, _ := a.Run.Run(ctx, "", "journalctl", "-u", unit(name), "-n", "80", "--no-pager", "-o", "short-iso")
	return map[string]any{"checks": checks, "logs": logs}, nil
}
