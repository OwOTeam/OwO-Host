package agent

import (
	"context"
	"crypto/rand"
	"fmt"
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

// lanDevice is the device the LAN's gateway is reached through; "" when there is no route.
func (a *Agent) lanDevice(ctx context.Context, i hostadmin.Interface) string {
	out, _ := a.Run.Run(ctx, "", "ip", "route", "get", i.Gateway.LANGateway.String())
	return hostadmin.RouteDevice(out)
}

// forwardingSettings are the kernel settings a gateway needs. With an IPv6 network, IPv6 is
// forwarded too; a host that forwards IPv6 stops taking router advertisements unless accept_ra is
// 2, and would lose its own IPv6 address and route, so the LAN device gets that first.
func forwardingSettings(i hostadmin.Interface, device string) []string {
	out := []string{"net.ipv4.ip_forward=1"}
	if i.Address6.IsValid() {
		if device != "" {
			// With slashes: sysctl would read the dot in a VLAN device's name, enp3s0.100, as a separator.
			out = append(out, "net/ipv6/conf/"+device+"/accept_ra=2")
		}
		out = append(out, "net.ipv6.conf.all.forwarding=1")
	}
	return out
}

// setUpGateway turns on IP forwarding for good and installs the SSH/RDP guard.
func (a *Agent) setUpGateway(ctx context.Context, i hostadmin.Interface) error {
	settings := forwardingSettings(i, a.lanDevice(ctx, i))
	if err := writeFile(a.Paths.Sysctl, []byte(strings.Join(settings, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	for _, s := range settings {
		if _, err := a.run(ctx, 30*time.Second, "", "forwardFailed", "sysctl", "-w", s); err != nil {
			return err
		}
	}
	return a.writeGuard(ctx, i)
}

const guardUnit = "wg-home-firewall.service"

// writeGuard writes the guard script and its unit and runs it, which replaces the rules.
func (a *Agent) writeGuard(ctx context.Context, i hostadmin.Interface) error {
	if err := writeFile(a.Paths.GuardFile, []byte(i.GuardScript()), 0o700); err != nil {
		return err
	}
	unitText := fmt.Sprintf(`[Unit]
Description=SSH/RDP guard for WireGuard %s (OwO! Host)
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=%s
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
`, i.Name, a.Paths.GuardFile)
	if err := writeFile(a.Paths.GuardUnit, []byte(unitText), 0o644); err != nil {
		return err
	}
	a.systemctl(ctx, "daemon-reload")
	if _, err := a.run(ctx, time.Minute, "", "guardFailed", "systemctl", "enable", guardUnit); err != nil {
		return err
	}
	_, err := a.run(ctx, time.Minute, "", "guardFailed", "systemctl", "restart", guardUnit)
	return err
}

// tables are the guard's two rule sets: IPv4, and IPv6 where ip6tables is installed.
func (a *Agent) tables() []string {
	if a.Run.Has("ip6tables") {
		return []string{"iptables", "ip6tables"}
	}
	return []string{"iptables"}
}

// closePort takes away the guard's rule that let WireGuard's old port in.
func (a *Agent) closePort(ctx context.Context, port int) {
	rule := []string{"-D", "INPUT", "-p", "udp", "--dport", strconv.Itoa(port), "-j", "ACCEPT"}
	for _, table := range a.tables() {
		for range 5 {
			if _, err := a.Run.Run(ctx, "", table, rule...); err != nil {
				break
			}
		}
	}
}

// removeGuard stops the guard and takes its rules out; the interface is going away.
func (a *Agent) removeGuard(ctx context.Context, i hostadmin.Interface) {
	a.Run.Run(ctx, "", "systemctl", "disable", "--now", guardUnit)
	for _, table := range a.tables() {
		for range 5 {
			if _, err := a.Run.Run(ctx, "", table, "-D", "INPUT", "-j", hostadmin.GuardChain); err != nil {
				break
			}
		}
	}
	a.closePort(ctx, i.ListenPort)
	for _, table := range a.tables() {
		a.Run.Run(ctx, "", table, "-F", hostadmin.GuardChain)
		a.Run.Run(ctx, "", table, "-X", hostadmin.GuardChain)
	}
	os.Remove(a.Paths.GuardFile)
	os.Remove(a.Paths.GuardUnit)
	a.systemctl(ctx, "daemon-reload")
}

// adoption is what the panel would make of a hand-written interface.
type adoption struct {
	iface   hostadmin.Interface
	parsed  hostadmin.Config
	guard   bool     // the old script's guard is installed
	skipped []string // client files that match no user on the server, or users who lost their address
	// known is the panel's own record, when its file was edited outside and is adopted again.
	known *hostadmin.Interface
}

// readAdoption reads the interface's file and, when the old wireguard-manager.sh set it up, its
// settings, client files and disabled users.
func (a *Agent) readAdoption(name string) (adoption, error) {
	var ad adoption
	if !hostadmin.ValidInterface(name) {
		return ad, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	if _, err := os.Stat(filepath.Join(a.Paths.State, interfaceRecord(name))); err == nil {
		changed, err := a.changedOutside(name)
		if err != nil {
			return ad, err
		}
		if !changed {
			return ad, hostadmin.Fail(http.StatusConflict, "exists")
		}
		known, err := a.loadInterface(name)
		if err != nil {
			return ad, err
		}
		ad.known = &known
	}
	text, err := os.ReadFile(a.confPath(name))
	if err != nil {
		return ad, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	if ad.parsed, err = hostadmin.ParseConfig(string(text)); err != nil {
		return ad, err
	}
	c := ad.parsed
	public, ok := hostadmin.PublicKeyOf(c.PrivateKey)
	if !ok {
		return ad, &hostadmin.Error{Status: http.StatusConflict, Code: "cannotAdopt", Detail: "PrivateKey"}
	}
	if ad.known != nil {
		ad.iface, ad.skipped = takeBack(*ad.known, c, public, a.Now().UTC())
		return ad, nil
	}
	i := hostadmin.Interface{Name: name, Address: c.Address, Address6: c.Address6, ListenPort: c.ListenPort, PrivateKey: c.PrivateKey, PublicKey: public, Extra: c.Extra, Peers: []hostadmin.Peer{}}

	// The old script's own settings.
	env := map[string]string{}
	if raw, err := os.ReadFile(filepath.Join(a.Paths.WireGuard, "home-manager.env")); err == nil {
		env = hostadmin.ParseEnv(string(raw))
		if v := env["WG_IF"]; v != "" && v != name {
			env = map[string]string{}
		}
	}
	// The guard script it wrote sets the same variables; it stands in when the env file is missing.
	if env["LAN_CIDR"] == "" {
		if raw, err := os.ReadFile(a.Paths.GuardFile); err == nil {
			for k, v := range hostadmin.ParseEnv(string(raw)) {
				if env[k] == "" {
					env[k] = v
				}
			}
		}
	}
	if _, err := os.Stat(a.Paths.GuardUnit); err == nil {
		ad.guard = true
	}

	// Client files: names, the clients' private keys and what their configurations say.
	clients := map[string]hostadmin.ClientFile{} // by public key
	names := map[string]string{}
	files, _ := filepath.Glob(filepath.Join(a.Paths.WGClients, "*.conf"))
	slices.Sort(files)
	var sample hostadmin.ClientFile
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		cf := hostadmin.ParseClientFile(string(raw))
		key, ok := hostadmin.PublicKeyOf(cf.PrivateKey)
		if !ok {
			continue
		}
		clients[key] = cf
		names[key] = strings.TrimSuffix(filepath.Base(f), ".conf")
		if sample.Endpoint == "" {
			sample = cf
		}
	}
	add := func(cp hostadmin.ConfigPeer, disabled bool) {
		p := hostadmin.Peer{ID: rand.Text()[:16], Name: cp.Name, PublicKey: cp.PublicKey, PresharedKey: cp.PresharedKey, Address: cp.Address, Address6: cp.Address6, Disabled: disabled, Created: a.Now().UTC()}
		if n := names[cp.PublicKey]; n != "" {
			p.Name = n
		}
		if cf, ok := clients[cp.PublicKey]; ok {
			p.PrivateKey = cf.PrivateKey
		}
		i.Peers = append(i.Peers, p)
	}
	for _, cp := range c.Peers {
		add(cp, false)
	}
	disabled, _ := filepath.Glob(filepath.Join(a.Paths.WGClients, "*.disabled.peer"))
	slices.Sort(disabled)
	for _, f := range disabled {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		peers, err := hostadmin.ParsePeers(string(raw))
		if err != nil {
			continue
		}
		for _, cp := range peers {
			if !slices.ContainsFunc(i.Peers, func(p hostadmin.Peer) bool { return p.PublicKey == cp.PublicKey }) {
				add(cp, true)
			}
		}
	}
	for key, name := range names {
		if !slices.ContainsFunc(i.Peers, func(p hostadmin.Peer) bool { return p.PublicKey == key }) {
			ad.skipped = append(ad.skipped, name)
		}
	}
	slices.Sort(ad.skipped)
	nameUsers(i.Peers)

	// A gateway: the LAN from the old settings, its gateway from them or else the clients' DNS.
	if lan, err := netip.ParsePrefix(env["LAN_CIDR"]); err == nil {
		gateways := append([]string{env["LAN_GATEWAY"]}, sample.DNS...)
		for _, candidate := range gateways {
			if gw, err := netip.ParseAddr(candidate); err == nil && lan.Contains(gw) {
				g := &hostadmin.Gateway{LANCIDR: lan.Masked(), LANGateway: gw}
				for _, key := range []string{"SSH_PORT", "RDP_PORT"} {
					if p, err := strconv.Atoi(env[key]); err == nil && p > 0 && p < 65536 {
						g.GuardPorts = append(g.GuardPorts, p)
					}
				}
				i.Gateway = g
				break
			}
		}
	}
	endpoint := env["ENDPOINT_HOST"]
	if endpoint == "" {
		endpoint = sample.Endpoint
	}
	i.Endpoint, i.DNS, i.Routes = endpoint, nil, nil
	for _, d := range sample.DNS {
		if v, err := netip.ParseAddr(d); err == nil && v.Zone() == "" {
			i.DNS = append(i.DNS, v)
		}
	}
	for _, r := range sample.Routes {
		if v, err := netip.ParsePrefix(r); err == nil {
			i.Routes = append(i.Routes, v)
		}
	}
	ad.iface = i
	return ad, nil
}

// takeBack is what the panel makes of its own interface after someone edited the file. The file says
// what the interface does and which users are enabled; the record adds what a file does not hold:
// the users' private keys, the disabled users, the gateway and the client settings. A disabled user
// whose address someone else has now is left out and named in skipped.
func takeBack(known hostadmin.Interface, c hostadmin.Config, public string, now time.Time) (i hostadmin.Interface, skipped []string) {
	i = known
	i.Address, i.Address6, i.ListenPort, i.Extra = c.Address, c.Address6, c.ListenPort, c.Extra
	i.PrivateKey, i.PublicKey, i.Peers = c.PrivateKey, public, []hostadmin.Peer{}
	for _, cp := range c.Peers {
		p := hostadmin.Peer{ID: rand.Text()[:16], PublicKey: cp.PublicKey, Created: now}
		if n := slices.IndexFunc(known.Peers, func(p hostadmin.Peer) bool { return p.PublicKey == cp.PublicKey }); n >= 0 {
			p = known.Peers[n]
		}
		if cp.Name != "" {
			p.Name = cp.Name
		}
		p.PresharedKey, p.Address, p.Address6, p.Disabled = cp.PresharedKey, cp.Address, cp.Address6, false
		i.Peers = append(i.Peers, p)
	}
	for _, p := range known.Peers {
		if !p.Disabled || slices.ContainsFunc(i.Peers, func(q hostadmin.Peer) bool { return q.PublicKey == p.PublicKey }) {
			continue
		}
		if slices.ContainsFunc(i.Peers, func(q hostadmin.Peer) bool {
			return q.Address == p.Address || p.Address6.IsValid() && q.Address6 == p.Address6
		}) {
			skipped = append(skipped, p.Name)
			continue
		}
		i.Peers = append(i.Peers, p)
	}
	nameUsers(i.Peers)
	return i, skipped
}

// nameUsers gives every user a unique name; a missing one is made from the key.
func nameUsers(peers []hostadmin.Peer) {
	seen := map[string]bool{}
	for n := range peers {
		p := &peers[n]
		if !hostadmin.ValidLabel(p.Name, 40) {
			key := strings.NewReplacer("/", "", "+", "").Replace(p.PublicKey)
			p.Name = "peer-" + key[:min(8, len(key))]
		}
		base := p.Name
		for k := 2; seen[p.Name]; k++ {
			p.Name = fmt.Sprintf("%s-%d", base, k)
		}
		seen[p.Name] = true
	}
}

func (a *Agent) adoptPreview(r *http.Request) (any, error) {
	ad, err := a.readAdoption(r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	i := ad.iface
	peers := []map[string]any{}
	for _, p := range i.Peers {
		peers = append(peers, map[string]any{"name": p.Name, "address": p.Address.String(), "address6": addr6(p.Address6), "disabled": p.Disabled, "hasKey": p.PrivateKey != ""})
	}
	view := map[string]any{
		"address": i.Address.String(), "address6": prefix6(i.Address6), "listenPort": i.ListenPort, "extra": append([]string{}, i.Extra...),
		"endpoint": i.Endpoint, "dns": strs(i.DNS), "routes": strs(i.Routes), "peers": peers,
		"gateway": nil, "guard": ad.guard, "skipped": append([]string{}, ad.skipped...),
	}
	if g := i.Gateway; g != nil {
		view["gateway"] = newGatewayView(g)
	}
	return view, nil
}

// adopt makes a hand-written interface the panel's. The new file must do exactly what the old one
// did; then it replaces the old one and reaches the running interface with syncconf, so connected
// clients stay connected. Everything the old setup used is packed into a backup first.
func (a *Agent) adopt(r *http.Request) (any, error) {
	var body struct {
		Endpoint    string
		DNS, Routes []string
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	ad, err := a.readAdoption(r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	i := ad.iface
	if err := i.SetClientSettings(body.Endpoint, body.DNS, body.Routes); err != nil {
		return nil, err
	}
	config, err := i.ServerConfig()
	if err != nil {
		return nil, err
	}
	again, err := hostadmin.ParseConfig(config)
	if err != nil || !hostadmin.SameEffect(ad.parsed, again) {
		return nil, hostadmin.Fail(http.StatusInternalServerError, "notEquivalent")
	}
	archive := filepath.Join(a.Paths.State, "backups", "adopt-"+i.Name+"-"+a.Now().UTC().Format("20060102-150405")+".tar.gz")
	if err := os.MkdirAll(filepath.Dir(archive), 0o700); err != nil {
		return nil, err
	}
	sources := []string{a.Paths.WireGuard}
	for _, p := range []string{a.Paths.WGClients, a.Paths.GuardFile, a.Paths.GuardUnit, a.wgDir()} {
		if _, err := os.Stat(p); err == nil {
			sources = append(sources, p)
		}
	}
	if _, err := a.run(r.Context(), time.Minute, "", "backupFailed", "tar", append([]string{"-czf", archive}, sources...)...); err != nil {
		return nil, err
	}
	os.Chmod(archive, 0o600)
	if err := a.replace(r.Context(), i, false); err != nil {
		return nil, err
	}
	if old := ad.known; old != nil && i.Gateway != nil && (old.ListenPort != i.ListenPort || old.Address != i.Address || old.Address6 != i.Address6) {
		// The guard the panel wrote names the port and networks from before the edit.
		if old.ListenPort != i.ListenPort {
			a.closePort(r.Context(), old.ListenPort)
		}
		if err := a.setUpGateway(r.Context(), i); err != nil {
			return nil, err
		}
	}
	return map[string]any{"name": i.Name, "backup": archive, "peers": len(i.Peers)}, a.refreshFirewall(r.Context())
}

type check struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// diagnose answers what the old script's "diagnose" and "logs" did.
func (a *Agent) diagnose(r *http.Request) (any, error) {
	name := r.PathValue("name")
	text, err := os.ReadFile(a.confPath(name))
	if !hostadmin.ValidInterface(name) || err != nil {
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	ctx := r.Context()
	port := 0
	if c, err := hostadmin.ParseConfig(string(text)); err == nil {
		port = c.ListenPort
	}
	var gateway, ipv6 bool
	var endpoint string
	if i, err := a.loadInterface(name); err == nil {
		port, gateway, endpoint, ipv6 = i.ListenPort, i.Gateway != nil, i.Endpoint, i.Address6.IsValid()
	}
	checks := []check{{ID: "running", OK: a.systemctl(ctx, "is-active", unit(name)) == "active"}}
	if gateway {
		forward, _ := os.ReadFile(a.Paths.IPForward)
		checks = append(checks, check{ID: "forwarding", OK: strings.TrimSpace(string(forward)) == "1"})
		if ipv6 {
			forward6, _ := os.ReadFile(a.Paths.IPForward6)
			checks = append(checks, check{ID: "forwarding6", OK: strings.TrimSpace(string(forward6)) == "1"})
		}
		rules, _ := a.Run.Run(ctx, "", "iptables", "-S")
		checks = append(checks,
			check{ID: "udpOpen", OK: port > 0 && strings.Contains(rules, "-p udp") && strings.Contains(rules, fmt.Sprintf("--dport %d -j ACCEPT", port)), Detail: strconv.Itoa(port)},
			check{ID: "guard", OK: strings.Contains(rules, "-A INPUT -j "+hostadmin.GuardChain)})
	}
	sockets, _ := a.Run.Run(ctx, "", "ss", "-lun")
	checks = append(checks, check{ID: "listening", OK: port > 0 && strings.Contains(sockets, fmt.Sprintf(":%d ", port)), Detail: strconv.Itoa(port)})
	if endpoint != "" {
		lookup, cancel := context.WithTimeout(ctx, 3*time.Second)
		addrs, err := net.DefaultResolver.LookupHost(lookup, endpoint)
		cancel()
		checks = append(checks, check{ID: "endpoint", OK: err == nil && len(addrs) > 0, Detail: strings.Join(addrs, ", ")})
	}
	logs, _ := a.Run.Run(ctx, "", "journalctl", "-u", unit(name), "-n", "80", "--no-pager", "-o", "short-iso")
	return map[string]any{"checks": checks, "logs": logs}, nil
}

// repair does what the old script's "repair" did: forwarding and guard again, then restart.
func (a *Agent) repair(r *http.Request) (any, error) {
	i, err := a.loadInterface(r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	if i.Gateway != nil {
		if err := a.setUpGateway(r.Context(), i); err != nil {
			return nil, err
		}
	}
	if _, err := a.run(r.Context(), time.Minute, "", "serviceFailed", "systemctl", "enable", unit(i.Name)); err != nil {
		return nil, err
	}
	if _, err := a.run(r.Context(), time.Minute, "", "serviceFailed", "systemctl", "restart", unit(i.Name)); err != nil {
		return nil, err
	}
	return map[string]string{"name": i.Name}, nil
}
