package agent

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"owovm/internal/hostadmin"
)

type peerView struct {
	hostadmin.PeerStatus
	ID       string     `json:"id,omitempty"`
	Name     string     `json:"name,omitempty"`
	Address  string     `json:"address"`
	Disabled bool       `json:"disabled"`
	Created  *time.Time `json:"created,omitempty"`
}

type interfaceView struct {
	Name       string     `json:"name"`
	Managed    bool       `json:"managed"` // created by the panel, so its users can be changed
	Address    string     `json:"address,omitempty"`
	ListenPort int        `json:"listenPort,omitempty"`
	Endpoint   string     `json:"endpoint,omitempty"`
	DNS        []string   `json:"dns"`
	Routes     []string   `json:"routes"`
	PublicKey  string     `json:"publicKey,omitempty"`
	Active     bool       `json:"active"`
	Enabled    bool       `json:"enabled"`
	Peers      []peerView `json:"peers"`
}

func strs[T interface{ String() string }](items []T) []string {
	out := make([]string, len(items))
	for n, v := range items {
		out[n] = v.String()
	}
	return out
}

func unit(name string) string { return "wg-quick@" + name }

func (a *Agent) wgDir() string { return filepath.Join(a.Paths.State, "wireguard") }

// managed returns the interfaces the panel created, by name.
func (a *Agent) managed() ([]hostadmin.Interface, error) {
	files, err := filepath.Glob(filepath.Join(a.wgDir(), "*.json"))
	if err != nil {
		return nil, err
	}
	var list []hostadmin.Interface
	for _, f := range files {
		var i hostadmin.Interface
		if err := a.loadJSON(filepath.Join("wireguard", filepath.Base(f)), &i); err != nil {
			return nil, err
		}
		list = append(list, i)
	}
	return list, nil
}

func (a *Agent) loadInterface(name string) (hostadmin.Interface, error) {
	var i hostadmin.Interface
	if !hostadmin.ValidInterface(name) {
		return i, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	if _, err := os.Stat(filepath.Join(a.wgDir(), name+".json")); err != nil {
		if _, err := os.Stat(filepath.Join(a.Paths.WireGuard, name+".conf")); err == nil {
			return i, hostadmin.Fail(http.StatusForbidden, "notManaged")
		}
		return i, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	return i, a.loadJSON(filepath.Join("wireguard", name+".json"), &i)
}

func (a *Agent) systemctl(ctx context.Context, args ...string) string {
	out, _ := a.Run.Run(ctx, "", "systemctl", args...)
	return strings.TrimSpace(out)
}

func (a *Agent) wireGuard(r *http.Request) (any, error) {
	installed := a.Run.Has("wg") && a.Run.Has("wg-quick")
	view := map[string]any{"installed": installed, "canInstall": a.Run.Has("apt-get"), "interfaces": []interfaceView{}}
	if !installed {
		return view, nil
	}
	if out, err := a.Run.Run(r.Context(), "", "wg", "--version"); err == nil {
		view["version"] = strings.TrimSpace(out)
	}
	managed, err := a.managed()
	if err != nil {
		return nil, err
	}
	var list []interfaceView
	for _, i := range managed {
		list = append(list, interfaceView{
			Name: i.Name, Managed: true, Address: i.Address.String(), ListenPort: i.ListenPort, Endpoint: i.Endpoint,
			DNS: strs(i.DNS), Routes: strs(i.Routes), PublicKey: i.PublicKey, Peers: []peerView{},
		})
	}
	// Interfaces written by hand are listed too; only their service can be changed.
	confs, _ := filepath.Glob(filepath.Join(a.Paths.WireGuard, "*.conf"))
	for _, c := range confs {
		name := strings.TrimSuffix(filepath.Base(c), ".conf")
		if hostadmin.ValidInterface(name) && !slices.ContainsFunc(list, func(v interfaceView) bool { return v.Name == name }) {
			list = append(list, interfaceView{Name: name, DNS: []string{}, Routes: []string{}, Peers: []peerView{}})
		}
	}
	for n := range list {
		v := &list[n]
		v.Active = a.systemctl(r.Context(), "is-active", unit(v.Name)) == "active"
		v.Enabled = a.systemctl(r.Context(), "is-enabled", unit(v.Name)) == "enabled"
		var live []hostadmin.PeerStatus
		if v.Active {
			out, _ := a.Run.Run(r.Context(), "", "wg", "show", v.Name, "dump")
			live = hostadmin.ParseDump(out)
		}
		status := func(key string) hostadmin.PeerStatus {
			if i := slices.IndexFunc(live, func(s hostadmin.PeerStatus) bool { return s.PublicKey == key }); i >= 0 {
				return live[i]
			}
			return hostadmin.PeerStatus{PublicKey: key}
		}
		if v.Managed {
			i := managed[slices.IndexFunc(managed, func(i hostadmin.Interface) bool { return i.Name == v.Name })]
			for _, p := range i.Peers {
				created := p.Created
				v.Peers = append(v.Peers, peerView{PeerStatus: status(p.PublicKey), ID: p.ID, Name: p.Name, Address: p.Address.String(), Disabled: p.Disabled, Created: &created})
			}
			continue
		}
		for _, s := range live {
			v.Peers = append(v.Peers, peerView{PeerStatus: s, Address: s.AllowedIPs})
		}
	}
	view["interfaces"] = list
	return view, nil
}

func (a *Agent) installWireGuard(r *http.Request) (any, error) {
	if a.Run.Has("wg") && a.Run.Has("wg-quick") {
		return map[string]string{"result": "installed"}, nil
	}
	if !a.Run.Has("apt-get") {
		return nil, hostadmin.Fail(http.StatusNotImplemented, "noApt")
	}
	if _, err := a.run(r.Context(), 5*time.Minute, "", "installFailed", "apt-get", "update"); err != nil {
		return nil, err
	}
	if _, err := a.run(r.Context(), 10*time.Minute, "", "installFailed", "apt-get", "install", "-y", "--no-install-recommends", "wireguard-tools"); err != nil {
		return nil, err
	}
	return map[string]string{"result": "ok"}, nil
}

func (a *Agent) requireWireGuard() error {
	if !a.Run.Has("wg") || !a.Run.Has("wg-quick") {
		return hostadmin.Fail(http.StatusConflict, "notInstalled")
	}
	return nil
}

// apply saves the interface and writes its wg-quick file. A running interface takes the change
// with wg syncconf, which leaves the sessions of unchanged peers alone.
func (a *Agent) apply(ctx context.Context, i hostadmin.Interface) error {
	if err := a.saveJSON(filepath.Join("wireguard", i.Name+".json"), i); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(a.Paths.WireGuard, i.Name+".conf"), []byte(i.ServerConfig()), 0o600); err != nil {
		return err
	}
	if a.systemctl(ctx, "is-active", unit(i.Name)) != "active" {
		return nil
	}
	stripped, err := a.run(ctx, 30*time.Second, "", "syncFailed", "wg-quick", "strip", i.Name)
	if err != nil {
		return err
	}
	tmp := filepath.Join(a.wgDir(), "."+i.Name+".sync")
	if err := writeFile(tmp, []byte(stripped), 0o600); err != nil {
		return err
	}
	defer os.Remove(tmp)
	_, err = a.run(ctx, 30*time.Second, "", "syncFailed", "wg", "syncconf", i.Name, tmp)
	return err
}

func (a *Agent) createInterface(r *http.Request) (any, error) {
	if err := a.requireWireGuard(); err != nil {
		return nil, err
	}
	var body hostadmin.NewInterface
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(a.Paths.WireGuard, body.Name+".conf")); hostadmin.ValidInterface(body.Name) && err == nil {
		return nil, hostadmin.Fail(http.StatusConflict, "exists")
	}
	managed, err := a.managed()
	if err != nil {
		return nil, err
	}
	var ports []int
	for _, i := range managed {
		ports = append(ports, i.ListenPort)
	}
	i, err := body.Check(ports)
	if err != nil {
		return nil, err
	}
	if i.PrivateKey, i.PublicKey, err = hostadmin.GenerateKey(); err != nil {
		return nil, err
	}
	if err := a.apply(r.Context(), i); err != nil {
		return nil, err
	}
	if _, err := a.run(r.Context(), time.Minute, "", "startFailed", "systemctl", "enable", "--now", unit(i.Name)); err != nil {
		return nil, err
	}
	return map[string]string{"name": i.Name}, nil
}

func (a *Agent) deleteInterface(r *http.Request) (any, error) {
	i, err := a.loadInterface(r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	// Stop it first: removing the file of a running interface would leave it up until reboot.
	if _, err := a.run(r.Context(), time.Minute, "", "stopFailed", "systemctl", "disable", "--now", unit(i.Name)); err != nil {
		return nil, err
	}
	for _, p := range []string{filepath.Join(a.Paths.WireGuard, i.Name+".conf"), filepath.Join(a.wgDir(), i.Name+".json")} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return map[string]string{"result": "ok"}, nil
}

var serviceActions = []string{"start", "stop", "restart", "enable", "disable"}

func (a *Agent) serviceAction(r *http.Request) (any, error) {
	name := r.PathValue("name")
	var body struct{ Action string }
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if !slices.Contains(serviceActions, body.Action) {
		return nil, hostadmin.Fail(http.StatusBadRequest, "invalid")
	}
	if _, err := os.Stat(filepath.Join(a.Paths.WireGuard, name+".conf")); !hostadmin.ValidInterface(name) || err != nil {
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	if _, err := a.run(r.Context(), time.Minute, "", "serviceFailed", "systemctl", body.Action, unit(name)); err != nil {
		return nil, err
	}
	return map[string]string{"result": "ok"}, nil
}

func (a *Agent) addPeer(r *http.Request) (any, error) {
	i, err := a.loadInterface(r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	var body struct{ Name, Address, PublicKey string }
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if !hostadmin.ValidLabel(body.Name, 40) {
		return nil, hostadmin.Fail(http.StatusBadRequest, "name")
	}
	if slices.ContainsFunc(i.Peers, func(p hostadmin.Peer) bool { return p.Name == body.Name }) {
		return nil, hostadmin.Fail(http.StatusConflict, "exists")
	}
	p := hostadmin.Peer{ID: rand.Text()[:16], Name: body.Name, PresharedKey: hostadmin.GeneratePresharedKey(), Created: a.Now().UTC()}
	if body.Address == "" {
		if p.Address, err = i.NextAddress(); err != nil {
			return nil, err
		}
	} else if p.Address, err = netip.ParseAddr(body.Address); err != nil || !i.AddressFree(p.Address) {
		return nil, hostadmin.Fail(http.StatusBadRequest, "address")
	}
	private := ""
	if body.PublicKey = strings.TrimSpace(body.PublicKey); body.PublicKey != "" {
		if !hostadmin.ValidKey(body.PublicKey) {
			return nil, hostadmin.Fail(http.StatusBadRequest, "publicKey")
		}
		p.PublicKey = body.PublicKey
	} else if private, p.PublicKey, err = hostadmin.GenerateKey(); err != nil {
		return nil, err
	}
	if slices.ContainsFunc(i.Peers, func(q hostadmin.Peer) bool { return q.PublicKey == p.PublicKey }) {
		return nil, hostadmin.Fail(http.StatusConflict, "exists")
	}
	i.Peers = append(i.Peers, p)
	if err := a.apply(r.Context(), i); err != nil {
		return nil, err
	}
	// The client's private key is in this reply only; the helper does not keep it.
	answer := map[string]any{"id": p.ID, "name": p.Name, "address": p.Address.String()}
	if private != "" {
		answer["config"] = i.ClientConfig(p, private)
	} else {
		answer["config"] = i.ClientConfig(p, "<客户端私钥>")
	}
	return answer, nil
}

func (a *Agent) findPeer(r *http.Request) (hostadmin.Interface, int, error) {
	i, err := a.loadInterface(r.PathValue("name"))
	if err != nil {
		return i, 0, err
	}
	n := slices.IndexFunc(i.Peers, func(p hostadmin.Peer) bool { return p.ID == r.PathValue("id") })
	if n < 0 {
		return i, 0, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	return i, n, nil
}

func (a *Agent) updatePeer(r *http.Request) (any, error) {
	i, n, err := a.findPeer(r)
	if err != nil {
		return nil, err
	}
	var body struct{ Disabled bool }
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	i.Peers[n].Disabled = body.Disabled
	return map[string]string{"name": i.Peers[n].Name}, a.apply(r.Context(), i)
}

func (a *Agent) deletePeer(r *http.Request) (any, error) {
	i, n, err := a.findPeer(r)
	if err != nil {
		return nil, err
	}
	name := i.Peers[n].Name
	i.Peers = slices.Delete(i.Peers, n, n+1)
	return map[string]string{"name": name}, a.apply(r.Context(), i)
}
