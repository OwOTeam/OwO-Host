package agent

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"owohost/internal/hostadmin"
)

// The tests' networks must not depend on the machine they run on.
func init() { hostNetworks = func() []hostNetwork { return nil } }

func connectedTo(t *testing.T, networks ...hostNetwork) {
	old := hostNetworks
	hostNetworks = func() []hostNetwork { return networks }
	t.Cleanup(func() { hostNetworks = old })
}

func network(device, prefix string) hostNetwork {
	return hostNetwork{device, netip.MustParsePrefix(prefix)}
}

func TestAServersNetworkMustNotBeOneTheHostIsIn(t *testing.T) {
	a, f, p := newAgent(t)
	connectedTo(t, network("enp3s0", "192.168.1.0/24"), network("enp3s0", "2001:db8:1::/64"), network("wg0", "10.8.0.0/24"))
	body := func(address, address6 string) string {
		return `{"name":"wg0","address":"` + address + `","address6":"` + address6 + `","listenPort":51820,"endpoint":"vpn.example.com","dns":[],"routes":["0.0.0.0/0"]}`
	}
	for _, bad := range []string{body("192.168.1.50/24", ""), body("192.168.0.1/16", ""), body("192.168.1.129/30", ""), body("10.9.0.1/24", "2001:db8:1::9/64")} {
		code, answer := call(t, a, "POST", "/v1/wireguard/interfaces", bad)
		if code != 409 || answer["error"] != "networkTaken" || !strings.Contains(answer["detail"].(string), "enp3s0") {
			t.Errorf("%s: %d %v", bad, code, answer)
		}
	}
	if _, err := os.Stat(filepath.Join(p.WireGuard, "wg0.conf")); err == nil || f.ran("systemctl enable") {
		t.Fatal("nothing is written or started")
	}
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces", body("10.8.0.1/24", "")); code != 200 {
		t.Fatalf("its own network is no clash: %d %v", code, answer)
	}
	settings := `{"endpoint":"vpn.example.com","listenPort":51820,"dns":[],"routes":[],"address6":"2001:db8:1::9/64"}`
	if _, answer := call(t, a, "PUT", "/v1/wireguard/interfaces/wg0", settings); answer["error"] != "networkTaken" {
		t.Fatalf("%v", answer)
	}

	// The LAN moved onto the tunnel's network: the interface can still be changed and deleted.
	connectedTo(t, network("enp3s0", "10.8.0.0/24"))
	if code, answer := call(t, a, "PUT", "/v1/wireguard/interfaces/wg0", strings.Replace(settings, "2001:db8:1::9/64", "", 1)); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	if code, answer := call(t, a, "DELETE", "/v1/wireguard/interfaces/wg0", ""); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
}

func TestAClientTunnelMustNotTakeTheLANAway(t *testing.T) {
	a, _, _ := newAgent(t)
	connectedTo(t, network("enp3s0", "192.168.1.0/24"), network("enp3s0", "2001:db8:1::/64"))
	file := func(address, routes string) string {
		return strings.NewReplacer("10.8.0.2/32", address, "0.0.0.0/0", routes).Replace(clientFile)
	}
	for _, bad := range [][2]string{{"10.8.0.2/32", "192.168.1.0/24"}, {"10.8.0.2/32", "10.8.0.0/24, 192.168.1.128/25"}, {"192.168.1.9/24", "10.8.0.0/24"}, {"10.8.0.2/32", "2001:db8:1::/64"}} {
		if code, answer := call(t, a, "POST", "/v1/wireguard/clients/import", importBody("office", file(bad[0], bad[1]))); code != 409 || answer["error"] != "networkTaken" {
			t.Errorf("%v: %d %v", bad, code, answer)
		}
	}
	// Wider routes lose to the LAN's own, so full tunnels in either spelling and company networks work.
	for name, routes := range map[string]string{"full": "0.0.0.0/0, ::/0", "halves": "0.0.0.0/1, 128.0.0.0/1", "wide": "192.168.0.0/16", "split": "10.8.0.0/24"} {
		if code, answer := call(t, a, "POST", "/v1/wireguard/clients/import", importBody(name, file("10.8.0.2/32", routes))); code != 200 {
			t.Errorf("%s: %d %v", name, code, answer)
		}
	}
	form := `{"name":"form","addresses":["10.8.0.2/32"],"dns":[],"mtu":0,"publicKey":"` + clientServer + `","endpoint":"vpn.example.com:51821","allowedIps":["192.168.1.0/24"],"keepalive":25}`
	if _, answer := call(t, a, "POST", "/v1/wireguard/clients", form); answer["error"] != "networkTaken" {
		t.Errorf("%v", answer)
	}

	// A tunnel that already has such a route keeps it, but gets no further one.
	connectedTo(t, network("enp3s0", "10.8.0.0/24"), network("enp4s0", "10.20.0.0/24"))
	change := `{"addresses":["10.8.0.2/32"],"dns":[],"mtu":1400,"publicKey":"` + clientServer + `","endpoint":"vpn.example.com:51821","allowedIps":["10.8.0.0/24"],"keepalive":25}`
	if code, answer := call(t, a, "PUT", "/v1/wireguard/clients/split", change); code != 200 {
		t.Errorf("%d %v", code, answer)
	}
	if _, answer := call(t, a, "PUT", "/v1/wireguard/clients/split", strings.Replace(change, `"10.8.0.0/24"]`, `"10.8.0.0/24","10.20.0.0/24"]`, 1)); answer["error"] != "networkTaken" {
		t.Errorf("%v", answer)
	}
}

func createWG(t *testing.T, a *Agent, name string, port string) {
	t.Helper()
	body := `{"name":"` + name + `","address":"10.8.0.1/24","listenPort":` + port + `,"endpoint":"vpn.example.com","dns":[],"routes":[]}`
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces", body); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
}

// A change wg refuses must not stay: it would block every later one and the next start.
func TestAChangeTheRunningInterfaceRefusesIsUndone(t *testing.T) {
	a, f, p := newAgent(t)
	createWG(t, a, "wg0", "51820")
	files := []string{filepath.Join(p.WireGuard, "wg0.conf"), filepath.Join(p.State, "wireguard", "wg0.json"), filepath.Join(p.State, "wireguard", "wg0.written")}
	read := func() (all string) {
		for _, name := range files {
			raw, _ := os.ReadFile(name)
			all += string(raw)
		}
		return all
	}
	before := read()
	f.answers["systemctl is-active wg-quick@wg0"] = "active\n"
	sync := "wg syncconf wg0 " + filepath.Join(p.WireGuard, ".wg0.sync")
	f.fail[sync] = "Key is not the correct length or format"
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/peers", `{"name":"phone"}`); code != 502 || answer["error"] != "syncFailed" {
		t.Fatalf("%d %v", code, answer)
	}
	if read() != before {
		t.Fatalf("not put back:\n%s", read())
	}
	delete(f.fail, sync)
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/peers", `{"name":"phone"}`); code != 200 {
		t.Fatalf("the next change works: %d %v", code, answer)
	}
}

// wg syncconf does not touch addresses, so a new IPv6 network needs a restart, and stopping runs the
// old file's PostDown.
func TestANewIPv6NetworkRestartsARunningInterface(t *testing.T) {
	a, f, p := newAgent(t)
	createWG(t, a, "wg0", "51820")
	conf := filepath.Join(p.WireGuard, "wg0.conf")
	settings := `{"endpoint":"vpn.example.com","listenPort":51820,"dns":[],"routes":[],"address6":"fd42::1/64"}`
	f.answers["systemctl is-active wg-quick@wg0"] = "active\n"
	f.calls = nil
	atStop := ""
	a.Run = &hooked{fake: f, before: func(line string) {
		if line == "systemctl stop wg-quick@wg0" {
			raw, _ := os.ReadFile(conf)
			atStop = string(raw)
		}
	}}
	if code, answer := call(t, a, "PUT", "/v1/wireguard/interfaces/wg0", settings); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	if atStop == "" || strings.Contains(atStop, "fd42") || !f.ran("systemctl start wg-quick@wg0") || f.ran("wg syncconf") {
		t.Fatalf("stopped with the old file, started with the new one: %v\n%s", f.calls, atStop)
	}
	if raw, _ := os.ReadFile(conf); !strings.Contains(string(raw), "fd42::1/64") {
		t.Fatalf("%s", raw)
	}

	// The same network again changes nothing that needs a restart.
	f.calls = nil
	if call(t, a, "PUT", "/v1/wireguard/interfaces/wg0", settings); f.ran("systemctl stop") || !f.ran("wg syncconf wg0") {
		t.Fatalf("%v", f.calls)
	}
	// It does not start: the old settings come back.
	f.fail["systemctl start wg-quick@wg0"] = "Job failed"
	if code, answer := call(t, a, "PUT", "/v1/wireguard/interfaces/wg0", strings.Replace(settings, "fd42::1", "fd43::1", 1)); code != 502 || answer["error"] != "restartFailed" {
		t.Fatalf("%d %v", code, answer)
	}
	if raw, _ := os.ReadFile(conf); !strings.Contains(string(raw), "fd42::1/64") {
		t.Fatalf("%s", raw)
	}
}

// hooked calls before ahead of every program.
type hooked struct {
	*fake
	before func(line string)
}

func (h *hooked) Run(ctx context.Context, input, name string, args ...string) (string, error) {
	h.before(name + " " + strings.Join(args, " "))
	return h.fake.Run(ctx, input, name, args...)
}

func TestBackupsOfOneInterfaceDoNotPushOutAnothers(t *testing.T) {
	a, _, p := newAgent(t)
	for range keepBackups {
		at := a.Now()
		a.Now = func() time.Time { return at.Add(time.Second) }
		if err := a.backup("wg-lan", []byte("lan")); err != nil {
			t.Fatal(err)
		}
	}
	for range keepBackups + 2 {
		at := a.Now()
		a.Now = func() time.Time { return at.Add(time.Second) }
		if err := a.backup("wg", []byte("wg")); err != nil {
			t.Fatal(err)
		}
	}
	lan, _ := filepath.Glob(filepath.Join(p.State, "backups", "wg-lan-*.conf"))
	all, _ := filepath.Glob(filepath.Join(p.State, "backups", "wg-*.conf"))
	if len(lan) != keepBackups || len(all) != 2*keepBackups {
		t.Fatalf("%d of wg-lan, %d in all", len(lan), len(all))
	}
}

func TestAnIPv6GatewayBehindAVLANDevice(t *testing.T) {
	i := hostadmin.Interface{Address6: netip.MustParsePrefix("fd42::1/64")}
	if got := forwardingSettings(i, "enp3s0.100"); got[1] != "net/ipv6/conf/enp3s0.100/accept_ra=2" {
		t.Fatalf("sysctl splits a dotted key at every dot: %v", got)
	}
}

func TestEditedOutsideAnInterfaceCanBeTakenOverAgain(t *testing.T) {
	a, f, p := newAgent(t)
	createWG(t, a, "wg0", "51820")
	add := func(name string) string {
		_, answer := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/peers", `{"name":"`+name+`"}`)
		return answer["id"].(string)
	}
	phone, tablet, laptop, old := add("phone"), add("tablet"), add("laptop"), add("old")
	for _, id := range []string{laptop, old} {
		if code, _ := call(t, a, "PUT", "/v1/wireguard/interfaces/wg0/peers/"+id, `{"disabled":true}`); code != 200 {
			t.Fatal(code)
		}
	}
	if _, answer := call(t, a, "GET", "/v1/wireguard/interfaces/wg0/adopt", ""); answer["error"] != "exists" {
		t.Fatalf("an untouched interface needs no adoption: %v", answer)
	}
	before, _ := a.loadInterface("wg0")
	keyOf := func(i hostadmin.Interface, name string) string {
		for _, one := range i.Peers {
			if one.Name == name {
				return one.PrivateKey
			}
		}
		return ""
	}

	// By hand: another port, no tablet, and a new user at the address of the disabled "old".
	conf := filepath.Join(p.WireGuard, "wg0.conf")
	raw, _ := os.ReadFile(conf)
	sections := strings.Split(strings.Replace(string(raw), "ListenPort = 51820", "ListenPort = 51999", 1), "\n[Peer]\n")
	edited := sections[0] + "\n[Peer]\n" + sections[1] + "\n[Peer]\n# client:tv\nPublicKey = " + generated(1) + "\nAllowedIPs = 10.8.0.5/32\n"
	os.WriteFile(conf, []byte(edited), 0o600)
	_, view := call(t, a, "GET", "/v1/wireguard", "")
	if view["interfaces"].([]any)[0].(map[string]any)["changedOutside"] != true {
		t.Fatalf("the page must know: %v", view)
	}
	if _, answer := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/peers", `{"name":"x"}`); answer["error"] != "changedOutside" {
		t.Fatalf("%v", answer)
	}
	code, preview := call(t, a, "GET", "/v1/wireguard/interfaces/wg0/adopt", "")
	if code != 200 || preview["listenPort"] != float64(51999) || preview["endpoint"] != "vpn.example.com" || len(preview["peers"].([]any)) != 3 || preview["skipped"].([]any)[0] != "old" {
		t.Fatalf("%d %v", code, preview)
	}
	if now, _ := os.ReadFile(conf); string(now) != edited {
		t.Fatal("the preview changes nothing")
	}
	f.answers["systemctl is-active wg-quick@wg0"] = "active\n"
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/adopt", `{"endpoint":"vpn.example.com","dns":[],"routes":["10.8.0.0/24"]}`); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	if !f.ran("tar -czf") || !f.ran("wg syncconf wg0") || f.ran("systemctl stop") {
		t.Fatalf("archived, then synced without dropping anyone: %v", f.calls)
	}
	after, _ := a.loadInterface("wg0")
	if after.ListenPort != 51999 || len(after.Peers) != 3 || after.Peers[0].ID != phone || keyOf(after, "phone") != keyOf(before, "phone") || keyOf(after, "laptop") != keyOf(before, "laptop") || keyOf(after, "phone") == "" || !after.Peers[2].Disabled {
		t.Fatalf("known users keep their keys, also disabled ones: %+v", after.Peers)
	}
	if keyOf(after, "tablet") != "" || tablet == "" {
		t.Fatal("a user taken out of the file is gone")
	}
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/peers", `{"name":"x"}`); code != 200 {
		t.Fatalf("editing works again: %d %v", code, answer)
	}
}
