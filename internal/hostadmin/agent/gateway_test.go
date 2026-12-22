package agent

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"owohost/internal/hostadmin"
)

// oldScriptHost lays out what wireguard-manager.sh left on the production host: wg0 with NAT, an
// enabled client with its file, a client whose file is gone, a disabled client and the guard.
func oldScriptHost(t *testing.T, p Paths) (serverConf string, iphonePriv string) {
	t.Helper()
	serverPriv, _, _ := hostadmin.GenerateKey()
	iphonePriv, iphonePub, _ := hostadmin.GenerateKey()
	_, padPub, _ := hostadmin.GenerateKey()
	oldPriv, oldPub, _ := hostadmin.GenerateKey()
	serverConf = "[Interface]\nAddress = 10.66.66.1/24\nListenPort = 51820\nPrivateKey = " + serverPriv + "\n\n" +
		hostadmin.NATLines("wg0", netip.MustParsePrefix("10.66.66.0/24"), netip.Prefix{}, "enp3s0")[0] + "\n" + hostadmin.NATLines("wg0", netip.MustParsePrefix("10.66.66.0/24"), netip.Prefix{}, "enp3s0")[1] + "\n" +
		"\n[Peer]\n# client:iphone\nPublicKey = " + iphonePub + "\nAllowedIPs = 10.66.66.2/32\n" +
		"\n[Peer]\n# client:ipad\nPublicKey = " + padPub + "\nAllowedIPs = 10.66.66.3/32\n"
	os.MkdirAll(p.WireGuard, 0o700)
	os.MkdirAll(p.WGClients, 0o700)
	os.WriteFile(filepath.Join(p.WireGuard, "wg0.conf"), []byte(serverConf), 0o600)
	os.WriteFile(filepath.Join(p.WireGuard, "home-manager.env"), []byte("WG_IF=wg0\nWG_PORT=51820\nLAN_CIDR=192.168.0.0/24\nLAN_GATEWAY=192.168.0.1\nSSH_PORT=22\nRDP_PORT=3389\nENDPOINT_HOST=home-proxy.owol.cc\n"), 0o600)
	client := func(priv, addr string) string {
		return "[Interface]\nPrivateKey = " + priv + "\nAddress = " + addr + "/32\nDNS = 192.168.0.1\n\n[Peer]\nPublicKey = s\nEndpoint = home-proxy.owol.cc:51820\nAllowedIPs = 10.66.66.0/24, 192.168.0.0/24\nPersistentKeepalive = 25\n"
	}
	os.WriteFile(filepath.Join(p.WGClients, "iphone.conf"), []byte(client(iphonePriv, "10.66.66.2")), 0o600)
	os.WriteFile(filepath.Join(p.WGClients, "laptop.conf"), []byte(client(oldPriv, "10.66.66.4")), 0o600)
	os.WriteFile(filepath.Join(p.WGClients, "laptop.disabled.peer"), []byte("[Peer]\n# client:laptop\nPublicKey = "+oldPub+"\nAllowedIPs = 10.66.66.4/32\n"), 0o600)
	strayPriv, _, _ := hostadmin.GenerateKey()
	os.WriteFile(filepath.Join(p.WGClients, "stray.conf"), []byte(client(strayPriv, "10.66.66.9")), 0o600)
	os.WriteFile(p.GuardUnit, []byte("[Service]\n"), 0o644)
	return serverConf, iphonePriv
}

func gatewayAgent(t *testing.T) (*Agent, *fake, Paths) {
	a, f, p := newAgent(t)
	dir := filepath.Dir(p.WireGuard)
	p.WGClients = filepath.Join(dir, "clients")
	p.GuardFile = filepath.Join(dir, "guard.sh")
	p.GuardUnit = filepath.Join(dir, "guard.service")
	p.Sysctl = filepath.Join(dir, "99-wireguard.conf")
	p.IPForward = filepath.Join(dir, "ip_forward")
	p.IPForward6 = filepath.Join(dir, "forwarding6")
	a.Paths = p
	return a, f, p
}

func TestAdoptingTheOldScriptsInterfaceKeepsWhatItDoes(t *testing.T) {
	a, f, p := gatewayAgent(t)
	original, iphonePriv := oldScriptHost(t, p)
	conf := filepath.Join(p.WireGuard, "wg0.conf")

	code, preview := call(t, a, "GET", "/v1/wireguard/interfaces/wg0/adopt", "")
	if code != 200 {
		t.Fatalf("%d %v", code, preview)
	}
	peers := preview["peers"].([]any)
	byName := map[string]map[string]any{}
	for _, x := range peers {
		byName[x.(map[string]any)["name"].(string)] = x.(map[string]any)
	}
	if len(peers) != 3 || byName["iphone"]["hasKey"] != true || byName["laptop"]["disabled"] != true || byName["laptop"]["hasKey"] != true {
		t.Fatalf("enabled, keyless and disabled clients are all taken over: %v", peers)
	}
	if _, ok := byName["ipad"]; !ok {
		t.Fatalf("a client whose file is gone keeps its comment's name: %v", peers)
	}
	if preview["endpoint"] != "home-proxy.owol.cc" || preview["guard"] != true || preview["gateway"] == nil {
		t.Fatalf("%v", preview)
	}
	if skipped := preview["skipped"].([]any); len(skipped) != 1 || skipped[0] != "stray" {
		t.Fatalf("a client file without a user on the server is reported: %v", skipped)
	}
	if raw, _ := os.ReadFile(conf); string(raw) != original {
		t.Fatal("the preview changes nothing")
	}

	f.answers["systemctl is-active wg-quick@wg0"] = "active\n"
	body := `{"endpoint":"home-proxy.owol.cc","dns":["192.168.0.1"],"routes":["10.66.66.0/24","192.168.0.0/24"]}`
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/adopt", body); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	written, _ := os.ReadFile(conf)
	before, _ := hostadmin.ParseConfig(original)
	after, err := hostadmin.ParseConfig(string(written))
	if err != nil || !hostadmin.SameEffect(before, after) {
		t.Fatalf("%v\n%s", err, written)
	}
	if !f.ran("tar -czf ") || !f.ran("wg syncconf wg0 ") || f.ran("systemctl restart wg-quick@wg0") {
		t.Fatalf("backed up first, then synced without a restart: %v", f.calls)
	}
	if raw, _ := os.ReadFile(p.GuardUnit); string(raw) != "[Service]\n" {
		t.Fatal("the guard stays as it was until a setting changes")
	}

	// Now the panel's: the iPhone's configuration can be downloaded again, with its QR code.
	_, view := call(t, a, "GET", "/v1/wireguard", "")
	wg0 := view["interfaces"].([]any)[0].(map[string]any)
	if wg0["managed"] != true || wg0["gateway"] == nil || len(wg0["extra"].([]any)) != 2 {
		t.Fatalf("%v", wg0)
	}
	var iphone string
	for _, x := range wg0["peers"].([]any) {
		if x.(map[string]any)["name"] == "iphone" {
			iphone = x.(map[string]any)["id"].(string)
		}
	}
	f.has["qrencode"] = true
	f.answers["qrencode -t SVG -o -"] = "<svg/>"
	_, cfg := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/peers/"+iphone+"/config", "")
	if !strings.Contains(cfg["config"].(string), "PrivateKey = "+iphonePriv) || strings.Contains(cfg["config"].(string), "PresharedKey") || cfg["qr"] != "<svg/>" {
		t.Fatalf("%v", cfg)
	}

	// Someone edits the file by hand: the panel stops instead of overwriting it.
	os.WriteFile(conf, append(written, []byte("# edited\n")...), 0o600)
	if code, answer := call(t, a, "PUT", "/v1/wireguard/interfaces/wg0/peers/"+iphone, `{"disabled":true}`); code != 409 || answer["error"] != "changedOutside" {
		t.Fatalf("%d %v", code, answer)
	}
	os.WriteFile(conf, written, 0o600)

	// Rotating gives new keys at the same address.
	_, rotated := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/peers/"+iphone+"/rotate", "")
	if strings.Contains(rotated["config"].(string), iphonePriv) || !strings.Contains(rotated["config"].(string), "Address = 10.66.66.2/32") {
		t.Fatalf("%v", rotated)
	}

	// A new port: the guard is rewritten with it and the old port's rule taken away.
	if code, answer := call(t, a, "PUT", "/v1/wireguard/interfaces/wg0", `{"endpoint":"home-proxy.owol.cc","listenPort":51888,"dns":["192.168.0.1"],"routes":[]}`); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	guard, _ := os.ReadFile(p.GuardFile)
	if !strings.Contains(string(guard), `WG_PORT="51888"`) || !strings.Contains(string(guard), `PORTS="22,3389"`) ||
		!f.ran("iptables -D INPUT -p udp --dport 51820 -j ACCEPT") || !f.ran("systemctl restart wg-home-firewall.service") {
		t.Fatalf("%s %v", guard, f.calls)
	}
	backups, _ := filepath.Glob(filepath.Join(p.State, "backups", "wg0-*.conf"))
	if len(backups) == 0 {
		t.Fatal("every rewrite keeps the old file")
	}
}

func TestAdoptRefusesWhatItCannotKeep(t *testing.T) {
	a, _, p := gatewayAgent(t)
	priv, _, _ := hostadmin.GenerateKey()
	os.MkdirAll(p.WireGuard, 0o700)
	os.WriteFile(filepath.Join(p.WireGuard, "wg1.conf"), []byte("[Interface]\nAddress = 10.1.0.1/24\nListenPort = 1\nPrivateKey = "+priv+"\nSaveConfig = true\n"), 0o600)
	if code, answer := call(t, a, "GET", "/v1/wireguard/interfaces/wg1/adopt", ""); code != 409 || answer["error"] != "cannotAdopt" || !strings.Contains(answer["detail"].(string), "SaveConfig") {
		t.Fatalf("%d %v", code, answer)
	}
}

func TestANewGatewayInterfaceForwardsAndGuards(t *testing.T) {
	a, f, p := gatewayAgent(t)
	f.answers["ip route get 192.168.0.1"] = "192.168.0.1 dev enp3s0 src 192.168.0.15 uid 0\n"
	body := `{"name":"wg0","address":"10.66.66.1/24","listenPort":51820,"endpoint":"vpn.example.com","dns":[],"routes":[],"gateway":{"lanCidr":"192.168.0.0/24","lanGateway":"192.168.0.1","guardPorts":[22]}}`
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces", body); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	conf, _ := os.ReadFile(filepath.Join(p.WireGuard, "wg0.conf"))
	if !strings.Contains(string(conf), "-o enp3s0 -j MASQUERADE") {
		t.Fatalf("%s", conf)
	}
	sysctl, _ := os.ReadFile(p.Sysctl)
	if string(sysctl) != "net.ipv4.ip_forward=1\n" || !f.ran("sysctl -w net.ipv4.ip_forward=1") || !f.ran("systemctl enable wg-home-firewall.service") {
		t.Fatalf("%s %v", sysctl, f.calls)
	}
	if info, err := os.Stat(p.GuardFile); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatal("guard script")
	}
	if _, answer := call(t, a, "POST", "/v1/wireguard/interfaces", strings.NewReplacer(`"wg0"`, `"wg1"`, "51820", "51821").Replace(body)); answer["error"] != "gatewayTaken" {
		t.Fatalf("one guard per host: %v", answer)
	}

	os.WriteFile(p.IPForward, []byte("1\n"), 0o644)
	f.answers["systemctl is-active wg-quick@wg0"] = "active\n"
	f.answers["iptables -S"] = "-A INPUT -p udp -m udp --dport 51820 -j ACCEPT\n-A INPUT -j WG-HOME-GUARD\n"
	f.answers["ss -lun"] = "UNCONN 0 0 0.0.0.0:51820 0.0.0.0:*\n"
	_, diag := call(t, a, "GET", "/v1/wireguard/interfaces/wg0/diagnose", "")
	for _, c := range diag["checks"].([]any) {
		c := c.(map[string]any)
		if c["id"] != "endpoint" && c["ok"] != true {
			t.Errorf("%v", c)
		}
	}

	if code, _ := call(t, a, "DELETE", "/v1/wireguard/interfaces/wg0", ""); code != 200 {
		t.Fatal(code)
	}
	if _, err := os.Stat(p.GuardFile); err == nil || !f.ran("iptables -X WG-HOME-GUARD") {
		t.Fatalf("the guard goes with its interface: %v", f.calls)
	}
}

// Without home-manager.env the guard script the old manager wrote supplies the LAN and the ports,
// and the clients' DNS the LAN's gateway.
func TestAdoptReadsTheGuardScriptWhenTheSettingsFileIsGone(t *testing.T) {
	a, _, p := gatewayAgent(t)
	oldScriptHost(t, p)
	os.Remove(filepath.Join(p.WireGuard, "home-manager.env"))
	os.WriteFile(p.GuardFile, []byte("#!/usr/bin/env bash\nset -euo pipefail\n\nCHAIN=\"WG-HOME-GUARD\"\nLAN_CIDR=\"192.168.0.0/24\"\nWG_CIDR=\"10.66.66.0/24\"\nSSH_PORT=\"22\"\nRDP_PORT=\"3389\"\nWG_PORT=\"51820\"\n\niptables -N \"${CHAIN}\" 2>/dev/null || true\n"), 0o700)
	_, preview := call(t, a, "GET", "/v1/wireguard/interfaces/wg0/adopt", "")
	g, ok := preview["gateway"].(map[string]any)
	if !ok || g["lanCidr"] != "192.168.0.0/24" || g["lanGateway"] != "192.168.0.1" || len(g["guardPorts"].([]any)) != 2 {
		t.Fatalf("%v", preview["gateway"])
	}
}

// A gateway with an IPv6 network forwards and masquerades IPv6 too. The LAN device keeps taking
// router advertisements (accept_ra=2, set before forwarding), or the host would lose its own IPv6
// address. Adding or taking away the IPv6 network later renumbers the users and rewrites the
// panel's own forwarding lines; the guard covers IPv6 with ip6tables.
func TestAGatewayForwardsIPv6(t *testing.T) {
	a, f, p := gatewayAgent(t)
	f.has["ip6tables"] = true
	f.answers["ip route get 192.168.0.1"] = "192.168.0.1 dev enp3s0 src 192.168.0.15 uid 0\n"
	body := `{"name":"wg0","address":"10.66.66.1/24","address6":"fd42:66::1/64","listenPort":51820,"endpoint":"vpn.example.com","dns":[],"routes":[],"gateway":{"lanCidr":"192.168.0.0/24","lanGateway":"192.168.0.1","lanCidr6":"2001:db8:1::/64","guardPorts":[22]}}`
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces", body); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	conf, _ := os.ReadFile(filepath.Join(p.WireGuard, "wg0.conf"))
	if !strings.Contains(string(conf), "Address = 10.66.66.1/24, fd42:66::1/64") || !strings.Contains(string(conf), "ip6tables -t nat -A POSTROUTING -s fd42:66::/64 -o enp3s0 -j MASQUERADE") {
		t.Fatalf("%s", conf)
	}
	sysctl, _ := os.ReadFile(p.Sysctl)
	if string(sysctl) != "net.ipv4.ip_forward=1\nnet/ipv6/conf/enp3s0/accept_ra=2\nnet.ipv6.conf.all.forwarding=1\n" {
		t.Fatalf("%s", sysctl)
	}
	ra, fwd := slices.Index(f.calls, "sysctl -w net/ipv6/conf/enp3s0/accept_ra=2"), slices.Index(f.calls, "sysctl -w net.ipv6.conf.all.forwarding=1")
	if ra < 0 || fwd < ra {
		t.Fatalf("accept_ra before forwarding: %v", f.calls)
	}
	if guard, _ := os.ReadFile(p.GuardFile); !strings.Contains(string(guard), "2001:db8:1::/64") {
		t.Fatalf("%s", guard)
	}

	_, peer := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/peers", `{"name":"phone"}`)
	if peer["address6"] != "fd42:66::2" || !strings.Contains(peer["config"].(string), "Address = 10.66.66.2/32, fd42:66::2/128") {
		t.Fatalf("%v", peer)
	}
	if _, answer := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/peers", `{"name":"laptop","address6":"fd43::9"}`); answer["error"] != "address6" {
		t.Fatalf("an address outside the IPv6 network: %v", answer)
	}

	// Taking IPv6 away: no IPv6 addresses or IPv6 forwarding lines left.
	settings := `{"endpoint":"vpn.example.com","listenPort":51820,"dns":[],"routes":[],"address6":""}`
	if code, answer := call(t, a, "PUT", "/v1/wireguard/interfaces/wg0", settings); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	conf, _ = os.ReadFile(filepath.Join(p.WireGuard, "wg0.conf"))
	if strings.Contains(string(conf), "fd42") || strings.Contains(string(conf), "ip6tables") || !strings.Contains(string(conf), "iptables -t nat -A POSTROUTING -s 10.66.66.0/24") {
		t.Fatalf("%s", conf)
	}
	// And back, with another network: users are renumbered into it.
	settings = strings.Replace(settings, `"address6":""`, `"address6":"fd99::1/64"`, 1)
	if code, answer := call(t, a, "PUT", "/v1/wireguard/interfaces/wg0", settings); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	conf, _ = os.ReadFile(filepath.Join(p.WireGuard, "wg0.conf"))
	if !strings.Contains(string(conf), "AllowedIPs = 10.66.66.2/32, fd99::2/128") || !strings.Contains(string(conf), "-s fd99::/64 -o enp3s0 -j MASQUERADE") {
		t.Fatalf("%s", conf)
	}

	os.WriteFile(p.IPForward, []byte("1\n"), 0o644)
	os.WriteFile(p.IPForward6, []byte("0\n"), 0o644)
	_, diag := call(t, a, "GET", "/v1/wireguard/interfaces/wg0/diagnose", "")
	found := false
	for _, c := range diag["checks"].([]any) {
		c := c.(map[string]any)
		if c["id"] == "forwarding6" {
			found = c["ok"] == false
		}
	}
	if !found {
		t.Fatalf("IPv6 forwarding is checked: %v", diag["checks"])
	}

	if code, _ := call(t, a, "DELETE", "/v1/wireguard/interfaces/wg0", ""); code != 200 || !f.ran("ip6tables -X WG-HOME-GUARD") {
		t.Fatalf("the IPv6 guard goes too: %v", f.calls)
	}
}
