package hostadmin

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// ClientTunnel is a WireGuard tunnel from this host to someone else's server. The helper keeps it
// as JSON and writes the wg-quick file from it, so only the settings below ever reach that file:
// PostUp and the like would run as root, and are refused.
type ClientTunnel struct {
	Name       string         `json:"name"`
	PrivateKey string         `json:"privateKey"`
	Addresses  []netip.Prefix `json:"addresses"`
	DNS        []string       `json:"dns,omitempty"` // addresses and search domains, as wg-quick takes them
	MTU        int            `json:"mtu,omitempty"`
	ListenPort int            `json:"listenPort,omitempty"` // kept from an imported file; usually none
	Peer       ClientPeer     `json:"peer"`
	Created    time.Time      `json:"created"`
}

// ClientPeer is the server a client tunnel connects to.
type ClientPeer struct {
	PublicKey    string         `json:"publicKey"`
	PresharedKey string         `json:"presharedKey,omitempty"`
	Endpoint     string         `json:"endpoint"` // host:port, [v6]:port
	AllowedIPs   []netip.Prefix `json:"allowedIps"`
	Keepalive    int            `json:"keepalive,omitempty"`
}

// ClientSettings is what the page sends to create or change a client tunnel. On a change an empty
// private or preshared key keeps the one there; on a new tunnel an empty private key is generated.
type ClientSettings struct {
	PrivateKey   string   `json:"privateKey"`
	Addresses    []string `json:"addresses"`
	DNS          []string `json:"dns"`
	MTU          int      `json:"mtu"`
	PublicKey    string   `json:"publicKey"`
	PresharedKey string   `json:"presharedKey"`
	Endpoint     string   `json:"endpoint"`
	AllowedIPs   []string `json:"allowedIps"`
	Keepalive    int      `json:"keepalive"`
}

// Apply checks the settings and writes them into c.
func (s ClientSettings) Apply(c *ClientTunnel) error {
	if key := strings.TrimSpace(s.PrivateKey); key != "" {
		if !ValidKey(key) {
			return invalid("privateKey")
		}
		c.PrivateKey = key
	}
	if c.PrivateKey == "" {
		private, _, err := GenerateKey()
		if err != nil {
			return err
		}
		c.PrivateKey = private
	}
	addresses, err := prefixes(s.Addresses, 4, false)
	if err != nil || len(addresses) == 0 {
		return invalid("address")
	}
	c.Addresses = addresses
	c.DNS = nil
	for _, d := range s.DNS {
		if d = strings.TrimSpace(d); d == "" {
			continue
		}
		if _, err := netip.ParseAddr(d); err != nil && (len(d) > 253 || !hostName.MatchString(d)) {
			return invalid("dns")
		}
		c.DNS = append(c.DNS, d)
	}
	if len(c.DNS) > 8 {
		return invalid("dns")
	}
	if s.MTU != 0 && (s.MTU < 576 || s.MTU > 9000) {
		return invalid("mtu")
	}
	c.MTU = s.MTU
	if !ValidKey(strings.TrimSpace(s.PublicKey)) {
		return invalid("publicKey")
	}
	c.Peer.PublicKey = strings.TrimSpace(s.PublicKey)
	if key := strings.TrimSpace(s.PresharedKey); key != "" {
		if !ValidKey(key) {
			return invalid("presharedKey")
		}
		c.Peer.PresharedKey = key
	}
	if c.Peer.Endpoint, err = clientEndpoint(s.Endpoint); err != nil {
		return err
	}
	routes, err := prefixes(s.AllowedIPs, 64, true)
	if err != nil || len(routes) == 0 {
		return invalid("allowedIps")
	}
	c.Peer.AllowedIPs = routes
	if s.Keepalive < 0 || s.Keepalive > 65535 {
		return invalid("keepalive")
	}
	c.Peer.Keepalive = s.Keepalive
	return nil
}

// prefixes reads addresses or networks; a bare address is one host. masked turns 10.0.0.1/24 into
// the network, as wg does with AllowedIPs.
func prefixes(items []string, most int, masked bool) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range items {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		p, err := netip.ParsePrefix(item)
		if err != nil {
			a, err := netip.ParseAddr(item)
			if err != nil || a.Zone() != "" {
				return nil, invalid("address")
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		if masked {
			p = p.Masked()
		}
		out = append(out, p)
	}
	if len(out) > most {
		return nil, invalid("address")
	}
	return out, nil
}

// clientEndpoint checks host:port; the host is an IP address or a DNS name.
func clientEndpoint(text string) (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(text))
	if err != nil {
		return "", invalid("serverEndpoint")
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", invalid("serverEndpoint")
	}
	if a, err := netip.ParseAddr(host); err == nil {
		if a.Zone() != "" {
			return "", invalid("serverEndpoint")
		}
	} else if len(host) > 253 || !hostName.MatchString(host) {
		return "", invalid("serverEndpoint")
	}
	return net.JoinHostPort(host, port), nil
}

// FullTunnel says whether all of the host's traffic goes through the tunnel.
func (c ClientTunnel) FullTunnel() bool {
	for _, p := range c.Peer.AllowedIPs {
		if p.Bits() == 0 {
			return true
		}
	}
	return false
}

// PublicKey is this host's key in the tunnel, the one the server's administrator needs.
func (c ClientTunnel) PublicKey() string {
	key, _ := PublicKeyOf(c.PrivateKey)
	return key
}

// Settings gives back what Apply took, keys left out, so a change can start from it.
func (c ClientTunnel) Settings() ClientSettings {
	return ClientSettings{
		Addresses: strsOf(c.Addresses), DNS: append([]string{}, c.DNS...), MTU: c.MTU, PublicKey: c.Peer.PublicKey,
		Endpoint: c.Peer.Endpoint, AllowedIPs: strsOf(c.Peer.AllowedIPs), Keepalive: c.Peer.Keepalive,
	}
}

func strsOf(items []netip.Prefix) []string {
	out := make([]string, len(items))
	for n, p := range items {
		out[n] = p.String()
	}
	return out
}

// Config is the wg-quick file.
func (c ClientTunnel) Config() string {
	var b strings.Builder
	b.WriteString("# Written by OwO! Host from its own records; edits here are replaced. Use the panel.\n")
	fmt.Fprintf(&b, "[Interface]\nPrivateKey = %s\nAddress = %s\n", c.PrivateKey, joinAddrs(c.Addresses))
	if len(c.DNS) > 0 {
		fmt.Fprintf(&b, "DNS = %s\n", strings.Join(c.DNS, ", "))
	}
	if c.MTU > 0 {
		fmt.Fprintf(&b, "MTU = %d\n", c.MTU)
	}
	if c.ListenPort > 0 {
		fmt.Fprintf(&b, "ListenPort = %d\n", c.ListenPort)
	}
	fmt.Fprintf(&b, "\n[Peer]\nPublicKey = %s\n", c.Peer.PublicKey)
	if c.Peer.PresharedKey != "" {
		fmt.Fprintf(&b, "PresharedKey = %s\n", c.Peer.PresharedKey)
	}
	fmt.Fprintf(&b, "Endpoint = %s\nAllowedIPs = %s\n", c.Peer.Endpoint, joinAddrs(c.Peer.AllowedIPs))
	if c.Peer.Keepalive > 0 {
		fmt.Fprintf(&b, "PersistentKeepalive = %d\n", c.Peer.Keepalive)
	}
	return b.String()
}

// ParseClientConfig reads a client file as a WireGuard app exports it: one [Interface] and one
// [Peer]. Only the settings ClientTunnel holds are accepted; anything else, PostUp above all,
// fails with the setting's name as the detail.
func ParseClientConfig(text string) (ClientTunnel, error) {
	var (
		c       ClientTunnel
		s       ClientSettings
		section string
		peers   int
	)
	format := func(n int) error {
		return &Error{Status: http.StatusBadRequest, Code: "configFormat", Detail: fmt.Sprintf("line %d", n)}
	}
	for n, line := range strings.Split(text, "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(line)
			switch section {
			case "[interface]":
			case "[peer]":
				if peers++; peers > 1 {
					return c, invalid("onePeer")
				}
			default:
				return c, format(n + 1)
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || section == "" {
			return c, format(n + 1)
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		list := strings.Split(value, ",")
		number := func(code string) (int, error) {
			v, err := strconv.Atoi(value)
			if err != nil {
				return 0, invalid(code)
			}
			return v, nil
		}
		var err error
		switch section + strings.ToLower(key) {
		case "[interface]privatekey":
			if value == "" {
				return c, invalid("privateKey")
			}
			s.PrivateKey = value
		case "[interface]address":
			s.Addresses = append(s.Addresses, list...)
		case "[interface]dns":
			s.DNS = append(s.DNS, list...)
		case "[interface]mtu":
			s.MTU, err = number("mtu")
		case "[interface]listenport":
			if c.ListenPort, err = number("port"); err == nil && (c.ListenPort < 1 || c.ListenPort > 65535) {
				err = invalid("port")
			}
		case "[peer]publickey":
			s.PublicKey = value
		case "[peer]presharedkey":
			s.PresharedKey = value
		case "[peer]endpoint":
			s.Endpoint = value
		case "[peer]allowedips":
			s.AllowedIPs = append(s.AllowedIPs, list...)
		case "[peer]persistentkeepalive":
			if strings.EqualFold(value, "off") {
				break
			}
			s.Keepalive, err = number("keepalive")
		default:
			return c, &Error{Status: http.StatusBadRequest, Code: "configKey", Detail: key}
		}
		if err != nil {
			return c, err
		}
	}
	if peers == 0 {
		return c, invalid("onePeer")
	}
	if s.PrivateKey == "" {
		return c, invalid("privateKey") // an imported file brings its key; none would mean a new one
	}
	return c, s.Apply(&c)
}

// LooksLikeClient says whether a hand-written wg-quick file is a client's: no listening port, one
// peer, and that peer has an endpoint. Such files are offered for import, not adoption.
func LooksLikeClient(text string) bool {
	var section string
	peers, endpoints, port := 0, 0, false
	for _, line := range strings.Split(text, "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.ToLower(strings.TrimSpace(line))
		if strings.HasPrefix(line, "[") {
			section = line
			if section == "[peer]" {
				peers++
			}
			continue
		}
		key, _, _ := strings.Cut(line, "=")
		switch section + strings.TrimSpace(key) {
		case "[interface]listenport":
			port = true
		case "[peer]endpoint":
			endpoints++
		}
	}
	return !port && peers == 1 && endpoints == 1
}
