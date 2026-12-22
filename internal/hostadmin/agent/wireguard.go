package agent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"owohost/internal/hostadmin"
)

type peerView struct {
	hostadmin.PeerStatus
	ID       string     `json:"id,omitempty"`
	Name     string     `json:"name,omitempty"`
	Address  string     `json:"address"`
	Address6 string     `json:"address6,omitempty"`
	Disabled bool       `json:"disabled"`
	HasKey   bool       `json:"hasKey"` // the server knows the client's private key, so the full configuration can be downloaded
	Created  *time.Time `json:"created,omitempty"`
}

type gatewayView struct {
	LANCIDR    string `json:"lanCidr"`
	LANGateway string `json:"lanGateway"`
	LANCIDR6   string `json:"lanCidr6,omitempty"`
	GuardPorts []int  `json:"guardPorts"`
}

func newGatewayView(g *hostadmin.Gateway) *gatewayView {
	return &gatewayView{LANCIDR: g.LANCIDR.String(), LANGateway: g.LANGateway.String(), LANCIDR6: prefix6(g.LANCIDR6), GuardPorts: g.GuardPorts}
}

// prefix6 and addr6 write an optional IPv6 value: "" when there is none.
func prefix6(p netip.Prefix) string {
	if !p.IsValid() {
		return ""
	}
	return p.String()
}

func addr6(a netip.Addr) string {
	if !a.IsValid() {
		return ""
	}
	return a.String()
}

type interfaceView struct {
	Name       string       `json:"name"`
	Managed    bool         `json:"managed"` // created or adopted by the panel, so its users can be changed
	Address    string       `json:"address,omitempty"`
	Address6   string       `json:"address6,omitempty"`
	ListenPort int          `json:"listenPort,omitempty"`
	Endpoint   string       `json:"endpoint,omitempty"`
	DNS        []string     `json:"dns"`
	Routes     []string     `json:"routes"`
	PublicKey  string       `json:"publicKey,omitempty"`
	Extra      []string     `json:"extra"`
	Gateway    *gatewayView `json:"gateway"`
	Active     bool         `json:"active"`
	Enabled    bool         `json:"enabled"`
	Peers      []peerView   `json:"peers"`
}

func strs[T interface{ String() string }](items []T) []string {
	out := make([]string, len(items))
	for n, v := range items {
		out[n] = v.String()
	}
	return out
}

func unit(name string) string { return "wg-quick@" + name }

func (a *Agent) wgDir() string               { return filepath.Join(a.Paths.State, "wireguard") }
func (a *Agent) confPath(name string) string { return filepath.Join(a.Paths.WireGuard, name+".conf") }

// managed returns the interfaces the panel created or adopted.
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
		if _, err := os.Stat(a.confPath(name)); err == nil {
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
	view := map[string]any{"installed": installed, "qr": a.Run.Has("qrencode"), "resolvconf": a.Run.Has("resolvconf"), "interfaces": []interfaceView{}, "clients": []clientView{}}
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
	list := []interfaceView{}
	for _, i := range managed {
		v := interfaceView{
			Name: i.Name, Managed: true, Address: i.Address.String(), Address6: prefix6(i.Address6), ListenPort: i.ListenPort, Endpoint: i.Endpoint,
			DNS: strs(i.DNS), Routes: strs(i.Routes), PublicKey: i.PublicKey, Extra: append([]string{}, i.Extra...), Peers: []peerView{},
		}
		if g := i.Gateway; g != nil {
			v.Gateway = newGatewayView(g)
		}
		list = append(list, v)
	}
	// Interfaces written by hand are listed too, until they are adopted only their service changes.
	// Client tunnels are listed apart.
	confs, _ := filepath.Glob(filepath.Join(a.Paths.WireGuard, "*.conf"))
	for _, c := range confs {
		name := strings.TrimSuffix(filepath.Base(c), ".conf")
		if hostadmin.ValidInterface(name) && !slices.ContainsFunc(list, func(v interfaceView) bool { return v.Name == name }) && !a.isClient(name) {
			list = append(list, interfaceView{Name: name, DNS: []string{}, Routes: []string{}, Extra: []string{}, Peers: []peerView{}})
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
				v.Peers = append(v.Peers, peerView{PeerStatus: status(p.PublicKey), ID: p.ID, Name: p.Name, Address: p.Address.String(), Address6: addr6(p.Address6), Disabled: p.Disabled, HasKey: p.PrivateKey != "", Created: &created})
			}
			continue
		}
		for _, s := range live {
			v.Peers = append(v.Peers, peerView{PeerStatus: s, Address: s.AllowedIPs})
		}
	}
	view["interfaces"] = list
	view["clients"] = a.clients(r.Context())
	return view, nil
}

func (a *Agent) requireWireGuard() error {
	if !a.Run.Has("wg") || !a.Run.Has("wg-quick") {
		return hostadmin.Fail(http.StatusConflict, "notInstalled")
	}
	return nil
}

func sum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// apply writes the interface's wg-quick file and saves it. The file is refused if someone edited
// it since the panel last wrote it, and the old one is kept in the backups. A running interface
// takes the change with wg syncconf, which leaves the sessions of unchanged peers alone.
func (a *Agent) apply(ctx context.Context, i hostadmin.Interface) error {
	conf := a.confPath(i.Name)
	written := filepath.Join("wireguard", i.Name+".written")
	var recorded string
	if err := a.loadJSON(written, &recorded); err != nil {
		return err
	}
	if current, err := os.ReadFile(conf); err == nil {
		if recorded != "" && sum(current) != recorded {
			return hostadmin.Fail(http.StatusConflict, "changedOutside")
		}
		if err := a.backup(i.Name, current); err != nil {
			return err
		}
	}
	text := []byte(i.ServerConfig())
	if err := a.saveJSON(filepath.Join("wireguard", i.Name+".json"), i); err != nil {
		return err
	}
	if err := writeFile(conf, text, 0o600); err != nil {
		return err
	}
	if err := a.saveJSON(written, sum(text)); err != nil {
		return err
	}
	if a.systemctl(ctx, "is-active", unit(i.Name)) != "active" {
		return nil
	}
	stripped, err := a.run(ctx, 30*time.Second, "", "syncFailed", "wg-quick", "strip", i.Name)
	if err != nil {
		return err
	}
	// Next to the configuration: Ubuntu's AppArmor profile for wg (26.04 and later) lets it read
	// /etc/wireguard and nothing under /var/lib. The name does not end in .conf, so it is never
	// taken for an interface.
	tmp := filepath.Join(a.Paths.WireGuard, "."+i.Name+".sync")
	if err := writeFile(tmp, []byte(stripped), 0o600); err != nil {
		return err
	}
	defer os.Remove(tmp)
	_, err = a.run(ctx, 30*time.Second, "", "syncFailed", "wg", "syncconf", i.Name, tmp)
	return err
}

const keepBackups = 20

// backup keeps a copy of a file about to be replaced; only the newest copies of each interface stay.
func (a *Agent) backup(name string, data []byte) error {
	dir := filepath.Join(a.Paths.State, "backups")
	if err := writeFile(filepath.Join(dir, name+"-"+a.Now().UTC().Format("20060102-150405.000")+".conf"), data, 0o600); err != nil {
		return err
	}
	old, _ := filepath.Glob(filepath.Join(dir, name+"-*.conf"))
	slices.Sort(old)
	for _, f := range old[:max(0, len(old)-keepBackups)] {
		os.Remove(f)
	}
	return nil
}

func (a *Agent) createInterface(r *http.Request) (any, error) {
	if err := a.requireWireGuard(); err != nil {
		return nil, err
	}
	var body hostadmin.NewInterface
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if _, err := os.Stat(a.confPath(body.Name)); hostadmin.ValidInterface(body.Name) && err == nil {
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
	if i.Gateway != nil {
		// One guard per host: it is a single set of rules for SSH and RDP.
		if slices.ContainsFunc(managed, func(m hostadmin.Interface) bool { return m.Gateway != nil }) {
			return nil, hostadmin.Fail(http.StatusConflict, "gatewayTaken")
		}
		device := a.lanDevice(r.Context(), i)
		if device == "" {
			return nil, hostadmin.Fail(http.StatusConflict, "lanDevice")
		}
		i.Extra = hostadmin.NATLines(i.Name, i.Address, i.Address6, device)
	}
	if i.PrivateKey, i.PublicKey, err = hostadmin.GenerateKey(); err != nil {
		return nil, err
	}
	if err := a.apply(r.Context(), i); err != nil {
		return nil, err
	}
	if i.Gateway != nil {
		if err := a.setUpGateway(r.Context(), i); err != nil {
			return nil, err
		}
	}
	if _, err := a.run(r.Context(), time.Minute, "", "startFailed", "systemctl", "enable", "--now", unit(i.Name)); err != nil {
		return nil, err
	}
	return map[string]string{"name": i.Name}, a.refreshFirewall(r.Context())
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
	if i.Gateway != nil {
		a.removeGuard(r.Context(), i)
	}
	if current, err := os.ReadFile(a.confPath(i.Name)); err == nil {
		if err := a.backup(i.Name, current); err != nil {
			return nil, err
		}
	}
	for _, p := range []string{a.confPath(i.Name), filepath.Join(a.wgDir(), i.Name+".json"), filepath.Join(a.wgDir(), i.Name+".written")} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	if err := a.dropDNSInterface(r.Context(), i.Name); err != nil {
		return nil, err
	}
	return map[string]string{"result": "ok"}, a.refreshFirewall(r.Context())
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
	if _, err := os.Stat(a.confPath(name)); !hostadmin.ValidInterface(name) || err != nil {
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	if _, err := a.run(r.Context(), time.Minute, "", "serviceFailed", "systemctl", body.Action, unit(name)); err != nil {
		return nil, err
	}
	return map[string]string{"result": "ok"}, nil
}

// updateInterface changes what clients are told and the port. The port reaches a running interface
// through syncconf; a gateway's guard opens the new port and closes the old one.
func (a *Agent) updateInterface(r *http.Request) (any, error) {
	i, err := a.loadInterface(r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	var body struct {
		Endpoint    string
		ListenPort  int
		DNS, Routes []string
		// Absent leaves them as they are; "" takes them away.
		Address6, LANCIDR6 *string
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	before := i
	if body.Address6 != nil {
		p, err := hostadmin.ParseAddress6(*body.Address6)
		if err != nil {
			return nil, err
		}
		if err := i.SetAddress6(p); err != nil {
			return nil, err
		}
	}
	if body.LANCIDR6 != nil && i.Gateway != nil {
		g, err := hostadmin.NewGateway{LANCIDR: i.Gateway.LANCIDR.String(), LANGateway: i.Gateway.LANGateway.String(), LANCIDR6: *body.LANCIDR6, GuardPorts: i.Gateway.GuardPorts}.Check()
		if err != nil {
			return nil, err
		}
		gateway := *i.Gateway
		gateway.LANCIDR6 = g.LANCIDR6
		i.Gateway = &gateway
	}
	if err := i.SetClientSettings(body.Endpoint, body.DNS, body.Routes); err != nil {
		return nil, err
	}
	ipv6Changed := i.Address6 != before.Address6
	if i.Gateway != nil && ipv6Changed {
		// The forwarding lines the panel wrote follow the IPv6 network; lines written by hand stay.
		if device := a.lanDevice(r.Context(), i); device != "" {
			old, next := hostadmin.NATLines(i.Name, before.Address, before.Address6, device), hostadmin.NATLines(i.Name, i.Address, i.Address6, device)
			if n := slices.Index(i.Extra, old[0]); n >= 0 && n+1 < len(i.Extra) && i.Extra[n+1] == old[1] {
				i.Extra = slices.Concat(i.Extra[:n], next, i.Extra[n+2:])
			}
		}
	}
	old := i.ListenPort
	if body.ListenPort != old {
		if body.ListenPort < 1 || body.ListenPort > 65535 {
			return nil, hostadmin.Fail(http.StatusBadRequest, "port")
		}
		managed, err := a.managed()
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(managed, func(m hostadmin.Interface) bool { return m.Name != i.Name && m.ListenPort == body.ListenPort }) {
			return nil, hostadmin.Fail(http.StatusConflict, "portTaken")
		}
		i.ListenPort = body.ListenPort
	}
	if err := a.apply(r.Context(), i); err != nil {
		return nil, err
	}
	if i.Gateway != nil && i.ListenPort != old {
		a.closePort(r.Context(), old)
	}
	if i.Gateway != nil && (i.ListenPort != old || ipv6Changed || i.Gateway.LANCIDR6 != before.Gateway.LANCIDR6) {
		// setUpGateway also turns IPv6 forwarding on for a new IPv6 network, and rewrites the guard.
		if err := a.setUpGateway(r.Context(), i); err != nil {
			return nil, err
		}
	}
	if i.ListenPort != old {
		return map[string]string{"name": i.Name}, a.refreshFirewall(r.Context())
	}
	return map[string]string{"name": i.Name}, nil
}

func (a *Agent) addPeer(r *http.Request) (any, error) {
	i, err := a.loadInterface(r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	var body struct{ Name, Address, Address6, PublicKey string }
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
	switch {
	case !i.Address6.IsValid() && body.Address6 != "":
		return nil, hostadmin.Fail(http.StatusBadRequest, "address6")
	case !i.Address6.IsValid():
	case body.Address6 == "":
		if p.Address6, err = i.NextAddress6(); err != nil {
			return nil, err
		}
	default:
		if p.Address6, err = netip.ParseAddr(body.Address6); err != nil || !i.AddressFree6(p.Address6) {
			return nil, hostadmin.Fail(http.StatusBadRequest, "address6")
		}
	}
	if body.PublicKey = strings.TrimSpace(body.PublicKey); body.PublicKey != "" {
		if !hostadmin.ValidKey(body.PublicKey) {
			return nil, hostadmin.Fail(http.StatusBadRequest, "publicKey")
		}
		p.PublicKey = body.PublicKey
	} else if p.PrivateKey, p.PublicKey, err = hostadmin.GenerateKey(); err != nil {
		return nil, err
	}
	if slices.ContainsFunc(i.Peers, func(q hostadmin.Peer) bool { return q.PublicKey == p.PublicKey }) {
		return nil, hostadmin.Fail(http.StatusConflict, "exists")
	}
	i.Peers = append(i.Peers, p)
	if err := a.apply(r.Context(), i); err != nil {
		return nil, err
	}
	answer := a.clientConfig(r.Context(), i, p)
	answer["id"], answer["name"], answer["address"], answer["address6"] = p.ID, p.Name, p.Address.String(), addr6(p.Address6)
	return answer, nil
}

// clientConfig is a peer's configuration and, when qrencode is installed, its QR code as SVG. A
// peer that brought its own key gets a placeholder where the private key goes.
func (a *Agent) clientConfig(ctx context.Context, i hostadmin.Interface, p hostadmin.Peer) map[string]any {
	private := p.PrivateKey
	if private == "" {
		private = "<client private key>"
	}
	config := i.ClientConfig(p, private)
	answer := map[string]any{"config": config, "hasKey": p.PrivateKey != ""}
	if p.PrivateKey != "" && a.Run.Has("qrencode") {
		if svg, err := a.run(ctx, 10*time.Second, config, "qrFailed", "qrencode", "-t", "SVG", "-o", "-"); err == nil {
			answer["qr"] = svg
		}
	}
	return answer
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

func (a *Agent) peerConfig(r *http.Request) (any, error) {
	i, n, err := a.findPeer(r)
	if err != nil {
		return nil, err
	}
	answer := a.clientConfig(r.Context(), i, i.Peers[n])
	answer["name"] = i.Peers[n].Name
	return answer, nil
}

// rotatePeer gives a user new keys at the same address; the old configuration stops working.
func (a *Agent) rotatePeer(r *http.Request) (any, error) {
	i, n, err := a.findPeer(r)
	if err != nil {
		return nil, err
	}
	p := &i.Peers[n]
	if p.PrivateKey, p.PublicKey, err = hostadmin.GenerateKey(); err != nil {
		return nil, err
	}
	p.PresharedKey = hostadmin.GeneratePresharedKey()
	if err := a.apply(r.Context(), i); err != nil {
		return nil, err
	}
	answer := a.clientConfig(r.Context(), i, *p)
	answer["name"] = p.Name
	return answer, nil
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
