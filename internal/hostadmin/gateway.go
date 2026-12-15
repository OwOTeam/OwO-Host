package hostadmin

import (
	"crypto/ecdh"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Gateway lets the tunnel's clients reach the LAN behind this host. It replaces what the old
// wireguard-manager.sh set up: NAT to the LAN, IP forwarding and a guard that keeps SSH and RDP
// to the LAN and the tunnel.
type Gateway struct {
	LANCIDR    netip.Prefix `json:"lanCidr"`
	LANGateway netip.Addr   `json:"lanGateway"`
	GuardPorts []int        `json:"guardPorts"` // TCP ports only the LAN and the tunnel may reach
}

// NewGateway is the page's request for a gateway.
type NewGateway struct {
	LANCIDR    string `json:"lanCidr"`
	LANGateway string `json:"lanGateway"`
	GuardPorts []int  `json:"guardPorts"`
}

func (n NewGateway) check() (Gateway, error) {
	lan, err := netip.ParsePrefix(strings.TrimSpace(n.LANCIDR))
	if err != nil || !lan.Addr().Is4() || lan != lan.Masked() {
		return Gateway{}, invalid("lan")
	}
	gw, err := netip.ParseAddr(strings.TrimSpace(n.LANGateway))
	if err != nil || !lan.Contains(gw) {
		return Gateway{}, invalid("lan")
	}
	if len(n.GuardPorts) > 8 || slices.ContainsFunc(n.GuardPorts, func(p int) bool { return p < 1 || p > 65535 }) {
		return Gateway{}, invalid("port")
	}
	return Gateway{LANCIDR: lan, LANGateway: gw, GuardPorts: n.GuardPorts}, nil
}

// Linux interface names that are safe inside the shell commands wg-quick runs for PostUp.
var linkName = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,15}$`)

// RouteDevice reads the device out of `ip route get <address>`.
func RouteDevice(out string) string {
	f := strings.Fields(out)
	if i := slices.Index(f, "dev"); i >= 0 && i+1 < len(f) && linkName.MatchString(f[i+1]) {
		return f[i+1]
	}
	return ""
}

// NATLines are the PostUp and PostDown lines that forward the tunnel to the LAN, the same lines
// the old script wrote.
func NATLines(name string, tunnel netip.Prefix, lanDevice string) []string {
	rules := func(op string) string {
		return fmt.Sprintf("iptables -%[1]s FORWARD -i %[2]s -j ACCEPT; iptables -%[1]s FORWARD -o %[2]s -j ACCEPT; iptables -t nat -%[1]s POSTROUTING -s %[3]s -o %[4]s -j MASQUERADE",
			op, name, tunnel.Masked(), lanDevice)
	}
	return []string{"PostUp = " + rules("A"), "PostDown = " + rules("D")}
}

// GuardChain is the iptables chain of the SSH/RDP guard; the name is the old script's, so an
// adopted host keeps its rules while the panel takes over.
const GuardChain = "WG-HOME-GUARD"

// GuardScript is the guard the wg-home-firewall service runs at boot: the guarded TCP ports only
// from the LAN and the tunnel, and the WireGuard port open. Running it again replaces the rules.
func (i Interface) GuardScript() string {
	ports := make([]string, len(i.Gateway.GuardPorts))
	for n, p := range i.Gateway.GuardPorts {
		ports[n] = strconv.Itoa(p)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "#!/usr/bin/env bash\n# Written by OwO! Host for %s; edits here are replaced. Use the panel.\nset -euo pipefail\n\n", i.Name)
	fmt.Fprintf(&b, "CHAIN=%q\nLAN_CIDR=%q\nWG_CIDR=%q\nPORTS=%q\nWG_PORT=%q\n\n", GuardChain, i.Gateway.LANCIDR, i.Address.Masked(), strings.Join(ports, ","), strconv.Itoa(i.ListenPort))
	b.WriteString(`iptables -N "${CHAIN}" 2>/dev/null || true
iptables -F "${CHAIN}"
iptables -A "${CHAIN}" -i lo -j RETURN
iptables -A "${CHAIN}" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
`)
	if len(ports) > 0 {
		b.WriteString(`iptables -A "${CHAIN}" -s "${LAN_CIDR}" -p tcp -m multiport --dports "${PORTS}" -j ACCEPT
iptables -A "${CHAIN}" -s "${WG_CIDR}" -p tcp -m multiport --dports "${PORTS}" -j ACCEPT
iptables -A "${CHAIN}" -p tcp -m multiport --dports "${PORTS}" -j REJECT
`)
	}
	b.WriteString(`iptables -C INPUT -j "${CHAIN}" 2>/dev/null || iptables -I INPUT 1 -j "${CHAIN}"
iptables -C INPUT -p udp --dport "${WG_PORT}" -j ACCEPT 2>/dev/null || iptables -I INPUT 1 -p udp --dport "${WG_PORT}" -j ACCEPT
`)
	return b.String()
}

// Config is a wg-quick file as read for adoption.
type Config struct {
	Address    netip.Prefix
	ListenPort int
	PrivateKey string
	Extra      []string // other [Interface] lines, "Key = value"
	Peers      []ConfigPeer
}

// ConfigPeer is one [Peer] of a server file. Name comes from a "# client:name" or "# name" comment.
type ConfigPeer struct {
	Name, PublicKey, PresharedKey string
	Address                       netip.Addr
}

func cannotAdopt(reason string) *Error {
	return &Error{Status: http.StatusConflict, Code: "cannotAdopt", Detail: reason}
}

// ParseConfig reads a server's wg-quick file. Anything the panel could not write back the same
// way is refused with the reason, so adopting never changes what the interface does.
func ParseConfig(text string) (Config, error) {
	c, err := parseConfig(text)
	if err == nil && (!c.Address.IsValid() || c.ListenPort == 0 || !ValidKey(c.PrivateKey)) {
		err = cannotAdopt("the [Interface] needs Address, ListenPort and PrivateKey")
	}
	return c, err
}

// ParsePeers reads a file of [Peer] sections only, like the old script's *.disabled.peer files.
func ParsePeers(text string) ([]ConfigPeer, error) {
	c, err := parseConfig(text)
	return c.Peers, err
}

func parseConfig(text string) (Config, error) {
	var c Config
	section := ""
	var peer *ConfigPeer
	finish := func() error {
		if peer == nil {
			return nil
		}
		if peer.PublicKey == "" || !peer.Address.IsValid() {
			return cannotAdopt("a [Peer] without PublicKey or AllowedIPs")
		}
		c.Peers = append(c.Peers, *peer)
		peer = nil
		return nil
	}
	for n, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, "#"):
			if peer != nil && peer.Name == "" {
				name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(line, "#")), "client:"))
				if ValidLabel(name, 40) {
					peer.Name = name
				}
			}
			continue
		case strings.EqualFold(line, "[Interface]"):
			if err := finish(); err != nil {
				return c, err
			}
			section = "interface"
			continue
		case strings.EqualFold(line, "[Peer]"):
			if err := finish(); err != nil {
				return c, err
			}
			section, peer = "peer", &ConfigPeer{}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok || key == "" || section == "" {
			return c, cannotAdopt(fmt.Sprintf("line %d is not a setting", n+1))
		}
		if section == "interface" {
			switch strings.ToLower(key) {
			case "address":
				p, err := netip.ParsePrefix(value)
				if err != nil || !p.Addr().Is4() || c.Address.IsValid() {
					return c, cannotAdopt("only one IPv4 Address is supported: " + value)
				}
				c.Address = p
			case "listenport":
				port, err := strconv.Atoi(value)
				if err != nil || port < 1 || port > 65535 {
					return c, cannotAdopt("ListenPort " + value)
				}
				c.ListenPort = port
			case "privatekey":
				c.PrivateKey = value
			case "saveconfig":
				if strings.EqualFold(value, "true") {
					return c, cannotAdopt("SaveConfig = true lets wg-quick rewrite the file")
				}
			default:
				c.Extra = append(c.Extra, key+" = "+value)
			}
			continue
		}
		switch strings.ToLower(key) {
		case "publickey":
			peer.PublicKey = value
		case "presharedkey":
			peer.PresharedKey = value
		case "allowedips":
			p, err := netip.ParsePrefix(value)
			if err != nil || !p.Addr().Is4() || p.Bits() != 32 {
				return c, cannotAdopt("AllowedIPs must be one IPv4 address: " + value)
			}
			peer.Address = p.Addr()
		default:
			return c, cannotAdopt("unsupported peer setting " + key)
		}
	}
	return c, finish()
}

// PublicKeyOf derives a WireGuard public key from a private one, like wg pubkey.
func PublicKeyOf(private string) (string, bool) {
	raw, err := base64.StdEncoding.DecodeString(private)
	if err != nil {
		return "", false
	}
	key, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return "", false
	}
	return base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()), true
}

// SameEffect says whether two files configure the interface the same way: names and comments
// aside, the same settings and the same peers with the same keys and addresses.
func SameEffect(a, b Config) bool {
	key := func(p ConfigPeer) string { return p.PublicKey + "|" + p.PresharedKey + "|" + p.Address.String() }
	peers := func(c Config) []string {
		list := make([]string, len(c.Peers))
		for n, p := range c.Peers {
			list[n] = key(p)
		}
		slices.Sort(list)
		return list
	}
	return a.Address == b.Address && a.ListenPort == b.ListenPort && a.PrivateKey == b.PrivateKey &&
		slices.Equal(a.Extra, b.Extra) && slices.Equal(peers(a), peers(b))
}

// ClientFile is what adoption reads from a client configuration the old script kept.
type ClientFile struct {
	PrivateKey string
	Address    netip.Addr
	DNS        []string
	Routes     []string
	Endpoint   string // host only
}

// ParseClientFile reads a client's wg-quick file loosely: it only supplies defaults.
func ParseClientFile(text string) ClientFile {
	var f ClientFile
	list := func(v string) []string {
		var out []string
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	for _, raw := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(raw), "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "privatekey":
			f.PrivateKey = value
		case "address":
			if p, err := netip.ParsePrefix(value); err == nil {
				f.Address = p.Addr()
			}
		case "dns":
			f.DNS = list(value)
		case "allowedips":
			f.Routes = list(value)
		case "endpoint":
			if i := strings.LastIndex(value, ":"); i > 0 {
				f.Endpoint = strings.Trim(value[:i], "[]")
			}
		}
	}
	return f
}

// ParseEnv reads the old script's home-manager.env: KEY=value lines written with printf %q.
func ParseEnv(text string) map[string]string {
	env := map[string]string{}
	for _, raw := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(raw), "=")
		if !ok || strings.HasPrefix(key, "#") {
			continue
		}
		if len(value) >= 2 && (value[0] == '\'' || value[0] == '"') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		env[key] = strings.ReplaceAll(value, `\`, "")
	}
	return env
}
