package hostadmin

import (
	"net/netip"
	"strings"
	"testing"
)

// A file as the old wireguard-manager.sh wrote it.
const scriptConf = `[Interface]
Address = 10.66.66.1/24
ListenPort = 51820
PrivateKey = %PRIV%

PostUp = iptables -A FORWARD -i wg0 -j ACCEPT; iptables -A FORWARD -o wg0 -j ACCEPT; iptables -t nat -A POSTROUTING -s 10.66.66.0/24 -o enp3s0 -j MASQUERADE
PostDown = iptables -D FORWARD -i wg0 -j ACCEPT; iptables -D FORWARD -o wg0 -j ACCEPT; iptables -t nat -D POSTROUTING -s 10.66.66.0/24 -o enp3s0 -j MASQUERADE

[Peer]
# client:iphone
PublicKey = %PUB%
AllowedIPs = 10.66.66.2/32
`

func TestParseConfigReadsTheScriptsFileAndWritesItBackTheSame(t *testing.T) {
	priv, _, _ := GenerateKey()
	_, peer, _ := GenerateKey()
	text := strings.NewReplacer("%PRIV%", priv, "%PUB%", peer).Replace(scriptConf)
	c, err := ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	if c.Address.String() != "10.66.66.1/24" || c.ListenPort != 51820 || len(c.Extra) != 2 || !strings.HasPrefix(c.Extra[0], "PostUp = iptables -A FORWARD") {
		t.Fatalf("%+v", c)
	}
	if len(c.Peers) != 1 || c.Peers[0].Name != "iphone" || c.Peers[0].Address.String() != "10.66.66.2" || c.Peers[0].PresharedKey != "" {
		t.Fatalf("%+v", c.Peers)
	}
	pub, _ := PublicKeyOf(priv)
	i := Interface{Name: "wg0", Address: c.Address, ListenPort: c.ListenPort, PrivateKey: priv, PublicKey: pub, Extra: c.Extra,
		Peers: []Peer{{Name: "iphone", PublicKey: peer, Address: c.Peers[0].Address}, {Name: "off", PublicKey: "x", Address: netip.MustParseAddr("10.66.66.3"), Disabled: true}}}
	written := i.ServerConfig()
	if strings.Contains(written, "PresharedKey") {
		t.Fatal("a peer without a preshared key must not get one: its client would stop working")
	}
	again, err := ParseConfig(written)
	if err != nil || !SameEffect(c, again) {
		t.Fatalf("%v\n%s", err, written)
	}
	i.Extra = i.Extra[:1]
	again, _ = ParseConfig(i.ServerConfig())
	if SameEffect(c, again) {
		t.Fatal("a dropped PostDown changes what the interface does")
	}
}

func TestParseConfigRefusesWhatItCannotKeep(t *testing.T) {
	priv, _, _ := GenerateKey()
	base := "[Interface]\nAddress = 10.0.0.1/24\nListenPort = 51820\nPrivateKey = " + priv + "\n"
	for label, text := range map[string]string{
		"save config": base + "SaveConfig = true\n",
		"two address": "[Interface]\nAddress = 10.0.0.1/24, fd00::1/64\nListenPort = 1\nPrivateKey = " + priv + "\n",
		"site route":  base + "[Peer]\nPublicKey = k\nAllowedIPs = 10.0.0.2/32, 192.168.5.0/24\n",
		"peer option": base + "[Peer]\nPublicKey = k\nAllowedIPs = 10.0.0.2/32\nEndpoint = 1.2.3.4:5\n",
		"no key":      "[Interface]\nAddress = 10.0.0.1/24\nListenPort = 1\n",
		"loose line":  base + "garbage\n",
		"peer no ips": base + "[Peer]\nPublicKey = k\n",
	} {
		if _, err := ParseConfig(text); AsError(err) == nil || AsError(err).Code != "cannotAdopt" {
			t.Errorf("%s: %v", label, err)
		}
	}
}

func TestOldScriptFiles(t *testing.T) {
	env := ParseEnv("INITIALIZED_AT=2026-12-10T21:35:00+01:00\nWG_IF=wg0\nLAN_CIDR=192.168.0.0/24\nENDPOINT_HOST=home-proxy.owol.cc\nSSH_PORT=22\nQUOTED='a\\ b'\n")
	if env["LAN_CIDR"] != "192.168.0.0/24" || env["ENDPOINT_HOST"] != "home-proxy.owol.cc" || env["QUOTED"] != "a b" {
		t.Fatalf("%v", env)
	}
	f := ParseClientFile("[Interface]\nPrivateKey = abc=\nAddress = 10.66.66.2/32\nDNS = 192.168.0.1\n\n[Peer]\nEndpoint = home-proxy.owol.cc:51820\nAllowedIPs = 10.66.66.0/24, 192.168.0.0/24\n")
	if f.PrivateKey != "abc=" || f.Address.String() != "10.66.66.2" || f.Endpoint != "home-proxy.owol.cc" || len(f.Routes) != 2 || f.DNS[0] != "192.168.0.1" {
		t.Fatalf("%+v", f)
	}
	peers, err := ParsePeers("[Peer]\n# client:old-laptop\nPublicKey = k\nAllowedIPs = 10.66.66.9/32\n")
	if err != nil || len(peers) != 1 || peers[0].Name != "old-laptop" {
		t.Fatalf("%v %+v", err, peers)
	}
	priv, pub, _ := GenerateKey()
	if got, ok := PublicKeyOf(priv); !ok || got != pub {
		t.Fatal("wg pubkey")
	}
}

func TestGatewayPieces(t *testing.T) {
	if RouteDevice("192.168.0.1 dev enp3s0 src 192.168.0.15 uid 0\n    cache\n") != "enp3s0" || RouteDevice("192.168.0.1 dev ;rm src x") != "" {
		t.Fatal("route device")
	}
	lines := NATLines("wg0", netip.MustParsePrefix("10.66.66.1/24"), "enp3s0")
	if lines[0] != "PostUp = iptables -A FORWARD -i wg0 -j ACCEPT; iptables -A FORWARD -o wg0 -j ACCEPT; iptables -t nat -A POSTROUTING -s 10.66.66.0/24 -o enp3s0 -j MASQUERADE" ||
		!strings.HasPrefix(lines[1], "PostDown = iptables -D FORWARD -i wg0") {
		t.Fatalf("the same lines the old script wrote: %v", lines)
	}
	i, err := NewInterface{Name: "wg0", Address: "10.66.66.1/24", ListenPort: 51820, Endpoint: "vpn.example.com",
		Gateway: &NewGateway{LANCIDR: "192.168.0.0/24", LANGateway: "192.168.0.1", GuardPorts: []int{22, 3389}}}.Check(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(i.Routes) != 2 || i.Routes[1].String() != "192.168.0.0/24" || len(i.DNS) != 1 || i.DNS[0].String() != "192.168.0.1" {
		t.Fatalf("a gateway's clients route the LAN and use its DNS: %v %v", i.Routes, i.DNS)
	}
	script := i.GuardScript()
	for _, want := range []string{`CHAIN="WG-HOME-GUARD"`, `LAN_CIDR="192.168.0.0/24"`, `WG_CIDR="10.66.66.0/24"`, `PORTS="22,3389"`, `WG_PORT="51820"`, "-j REJECT", `--dport "${WG_PORT}" -j ACCEPT`} {
		if !strings.Contains(script, want) {
			t.Errorf("guard lacks %s", want)
		}
	}
	for _, bad := range []NewGateway{{LANCIDR: "192.168.0.1/24", LANGateway: "192.168.0.1"}, {LANCIDR: "192.168.0.0/24", LANGateway: "10.0.0.1"}, {LANCIDR: "192.168.0.0/24", LANGateway: "192.168.0.1", GuardPorts: []int{0}}} {
		if _, err := (NewInterface{Name: "wg0", Address: "10.66.66.1/24", ListenPort: 1, Endpoint: "x", Gateway: &bad}).Check(nil); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}
