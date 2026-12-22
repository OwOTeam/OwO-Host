package hostadmin

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Interface is a WireGuard interface the panel manages: created by it or adopted. The helper keeps
// it as JSON and writes the wg-quick file from it, so disabled peers stay here and only enabled
// ones reach the file.
type Interface struct {
	Name    string       `json:"name"`
	Address netip.Prefix `json:"address"` // the server's address with the network's length, 10.8.0.1/24
	// Address6 is the server's IPv6 address with its network's length, fd42:8::1/64; optional.
	Address6   netip.Prefix   `json:"address6,omitzero"`
	ListenPort int            `json:"listenPort"`
	Endpoint   string         `json:"endpoint"` // host name or IP clients dial
	DNS        []netip.Addr   `json:"dns,omitempty"`
	Routes     []netip.Prefix `json:"routes"` // what clients send through the tunnel
	PrivateKey string         `json:"privateKey"`
	PublicKey  string         `json:"publicKey"`
	Extra      []string       `json:"extra,omitempty"` // other [Interface] lines, as written: PostUp, MTU…
	Gateway    *Gateway       `json:"gateway,omitempty"`
	Peers      []Peer         `json:"peers"`
}

// Peer is one WireGuard user.
type Peer struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	PublicKey    string     `json:"publicKey"`
	PresharedKey string     `json:"presharedKey,omitempty"` // users adopted from a hand-written file may have none
	PrivateKey   string     `json:"privateKey,omitempty"`   // the client's key when the server made it
	Address      netip.Addr `json:"address"`
	Address6     netip.Addr `json:"address6,omitzero"` // when the interface has an IPv6 network
	Disabled     bool       `json:"disabled"`
	Created      time.Time  `json:"created"`
}

// NewInterface is what the page sends to create an interface.
type NewInterface struct {
	Name       string      `json:"name"`
	Address    string      `json:"address"`
	Address6   string      `json:"address6"` // optional
	ListenPort int         `json:"listenPort"`
	Endpoint   string      `json:"endpoint"`
	DNS        []string    `json:"dns"`
	Routes     []string    `json:"routes"`
	Gateway    *NewGateway `json:"gateway"`
}

var (
	interfaceName = regexp.MustCompile(`^[a-zA-Z0-9_=+.-]{1,15}$`)
	hostName      = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)
)

// ValidInterface is wg-quick's rule for interface names.
func ValidInterface(name string) bool { return interfaceName.MatchString(name) }

// ValidNewInterface is the rule for interfaces made in the panel. systemd escapes "+" and "=" in a
// unit's name, so wg-quick@ would look for a file that is not there.
func ValidNewInterface(name string) bool {
	return ValidInterface(name) && !strings.ContainsAny(name, "+=")
}

func invalid(code string) *Error { return Fail(http.StatusBadRequest, code) }

// Check turns the request into an interface without keys or peers. taken lists ports other
// interfaces already use.
func (n NewInterface) Check(taken []int) (Interface, error) {
	if !ValidNewInterface(n.Name) {
		return Interface{}, invalid("name")
	}
	address, err := netip.ParsePrefix(strings.TrimSpace(n.Address))
	if err != nil || !address.Addr().Is4() || address.Bits() < 16 || address.Bits() > 30 ||
		address.Addr() == address.Masked().Addr() || address.Addr() == broadcast(address) {
		return Interface{}, invalid("address")
	}
	if n.ListenPort < 1 || n.ListenPort > 65535 {
		return Interface{}, invalid("port")
	}
	if slices.Contains(taken, n.ListenPort) {
		return Interface{}, Fail(http.StatusConflict, "portTaken")
	}
	i := Interface{Name: n.Name, Address: address, ListenPort: n.ListenPort, Peers: []Peer{}}
	if i.Address6, err = ParseAddress6(n.Address6); err != nil {
		return Interface{}, err
	}
	if n.Gateway != nil {
		g, err := n.Gateway.Check()
		if err != nil {
			return Interface{}, err
		}
		i.Gateway = &g
	}
	return i, i.SetClientSettings(n.Endpoint, n.DNS, n.Routes)
}

// ParseAddress6 reads the optional IPv6 address of an interface: a host address in a /48 to /120
// network that is not link-local or multicast. Empty means none.
func ParseAddress6(text string) (netip.Prefix, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return netip.Prefix{}, nil
	}
	p, err := netip.ParsePrefix(text)
	if err != nil || !p.Addr().Is6() || p.Addr().Is4In6() || p.Addr().Zone() != "" || p.Bits() < 48 || p.Bits() > 120 ||
		!p.Addr().IsGlobalUnicast() || p.Addr() == p.Masked().Addr() {
		return netip.Prefix{}, invalid("address6")
	}
	return p, nil
}

// SetAddress6 gives the interface a new IPv6 network, or takes it away when p is not valid. Every
// user gets an address in it, so their client configurations change.
func (i *Interface) SetAddress6(p netip.Prefix) error {
	if p == i.Address6 {
		return nil
	}
	i.Address6 = p
	for n := range i.Peers {
		i.Peers[n].Address6 = netip.Addr{}
	}
	if !p.IsValid() {
		return nil
	}
	for n := range i.Peers {
		a, err := i.NextAddress6()
		if err != nil {
			return err
		}
		i.Peers[n].Address6 = a
	}
	return nil
}

// plainAddr reads an address without a zone: netip takes any text after "%", line breaks included.
func plainAddr(text string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(text)
	return a, err == nil && a.Zone() == ""
}

// SetClientSettings checks and sets what goes into client configurations. Empty routes mean the
// tunnel's network, plus the LAN for a gateway; empty DNS means the LAN's gateway, if any.
func (i *Interface) SetClientSettings(endpoint string, dns, routes []string) error {
	endpoint = strings.TrimSpace(endpoint)
	if _, ok := plainAddr(endpoint); !ok && (len(endpoint) > 253 || !hostName.MatchString(endpoint)) {
		return invalid("endpoint")
	}
	i.Endpoint, i.DNS, i.Routes = endpoint, nil, nil
	for _, d := range dns {
		if d = strings.TrimSpace(d); d == "" {
			continue
		}
		a, ok := plainAddr(d)
		if !ok {
			return invalid("dns")
		}
		i.DNS = append(i.DNS, a)
	}
	for _, r := range routes {
		if r = strings.TrimSpace(r); r == "" {
			continue
		}
		p, err := netip.ParsePrefix(r)
		if err != nil || p != p.Masked() {
			return invalid("routes")
		}
		i.Routes = append(i.Routes, p)
	}
	if len(i.Routes) == 0 {
		i.Routes = []netip.Prefix{i.Address.Masked()}
		if i.Address6.IsValid() {
			i.Routes = append(i.Routes, i.Address6.Masked())
		}
		if i.Gateway != nil {
			i.Routes = append(i.Routes, i.Gateway.LANCIDR)
			if i.Gateway.LANCIDR6.IsValid() {
				i.Routes = append(i.Routes, i.Gateway.LANCIDR6)
			}
		}
	}
	if len(i.DNS) == 0 && i.Gateway != nil {
		i.DNS = []netip.Addr{i.Gateway.LANGateway}
	}
	return nil
}

func broadcast(p netip.Prefix) netip.Addr {
	a := p.Masked().Addr().As4()
	host := uint32(1)<<(32-p.Bits()) - 1
	v := uint32(a[0])<<24 | uint32(a[1])<<16 | uint32(a[2])<<8 | uint32(a[3]) | host
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
}

// Contains says whether a is a usable host address of the interface's network.
func (i Interface) Contains(a netip.Addr) bool {
	return a.Is4() && i.Address.Masked().Contains(a) && a != i.Address.Masked().Addr() && a != broadcast(i.Address)
}

// NextAddress is the lowest free host address in the network.
func (i Interface) NextAddress() (netip.Addr, error) {
	used := map[netip.Addr]bool{i.Address.Addr(): true}
	for _, p := range i.Peers {
		used[p.Address] = true
	}
	for a := i.Address.Masked().Addr().Next(); i.Contains(a); a = a.Next() {
		if !used[a] {
			return a, nil
		}
	}
	return netip.Addr{}, Fail(http.StatusConflict, "networkFull")
}

// AddressFree says whether a can go to a new peer.
func (i Interface) AddressFree(a netip.Addr) bool {
	return i.Contains(a) && a != i.Address.Addr() && !slices.ContainsFunc(i.Peers, func(p Peer) bool { return p.Address == a })
}

// maxIPv6Search bounds the walk for a free IPv6 address; a tunnel never has this many users.
const maxIPv6Search = 1 << 16

// NextAddress6 is the lowest free IPv6 host address in the interface's IPv6 network.
func (i Interface) NextAddress6() (netip.Addr, error) {
	network := i.Address6.Masked()
	used := map[netip.Addr]bool{i.Address6.Addr(): true}
	for _, p := range i.Peers {
		used[p.Address6] = true
	}
	a := network.Addr().Next()
	for range maxIPv6Search {
		if !network.Contains(a) {
			break
		}
		if !used[a] {
			return a, nil
		}
		a = a.Next()
	}
	return netip.Addr{}, Fail(http.StatusConflict, "networkFull")
}

// AddressFree6 says whether a can go to a new peer as its IPv6 address.
func (i Interface) AddressFree6(a netip.Addr) bool {
	network := i.Address6.Masked()
	return i.Address6.IsValid() && a.Is6() && network.Contains(a) && a != network.Addr() && a != i.Address6.Addr() &&
		!slices.ContainsFunc(i.Peers, func(p Peer) bool { return p.Address6 == a })
}

// serverAddresses is the interface's Address line: IPv4, then IPv6 when it has one.
func (i Interface) serverAddresses() string {
	if i.Address6.IsValid() {
		return i.Address.String() + ", " + i.Address6.String()
	}
	return i.Address.String()
}

// hostRoutes is a peer's own addresses as single-host networks: v4/32, then v6/128.
func (p Peer) hostRoutes() string {
	s := p.Address.String() + "/32"
	if p.Address6.IsValid() {
		s += ", " + p.Address6.String() + "/128"
	}
	return s
}

// GenerateKey makes a WireGuard key pair, base64 like wg genkey and wg pubkey print them.
func GenerateKey() (private, public string, err error) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(key.Bytes()), base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()), nil
}

// GeneratePresharedKey is wg genpsk: 32 random bytes.
func GeneratePresharedKey() string {
	key := make([]byte, 32)
	rand.Read(key)
	return base64.StdEncoding.EncodeToString(key)
}

// ValidKey accepts a base64 WireGuard key spelled the way wg writes it. Go's decoder also takes line
// breaks and a mistyped last letter, which wg refuses together with the whole file.
func ValidKey(key string) bool {
	raw, err := base64.StdEncoding.DecodeString(key)
	return err == nil && len(raw) == 32 && base64.StdEncoding.EncodeToString(raw) == key
}

func joinAddrs[T fmt.Stringer](items []T) string {
	parts := make([]string, len(items))
	for n, v := range items {
		parts[n] = v.String()
	}
	return strings.Join(parts, ", ")
}

// configFile builds a WireGuard file line by line. A value with a line break could add a setting of
// its own, PostUp (which runs as root) above all, so one spoils the whole file.
type configFile struct {
	b      strings.Builder
	broken bool
}

func (f *configFile) line(format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	f.broken = f.broken || strings.ContainsAny(text, "\r\n\x00")
	f.b.WriteString(text + "\n")
}

func (f *configFile) text() (string, error) {
	if f.broken {
		return "", invalid("lineBreak")
	}
	return f.b.String(), nil
}

// writtenByPanel opens the files in /etc/wireguard.
const writtenByPanel = "# Written by OwO! Host from its own records; edits here are replaced. Use the panel."

// ServerConfig is the wg-quick file. Peers that are disabled are left out.
func (i Interface) ServerConfig() (string, error) {
	var f configFile
	f.line(writtenByPanel)
	f.line("[Interface]")
	f.line("Address = %s", i.serverAddresses())
	f.line("ListenPort = %d", i.ListenPort)
	f.line("PrivateKey = %s", i.PrivateKey)
	for _, line := range i.Extra {
		f.line("%s", line)
	}
	for _, p := range i.Peers {
		if p.Disabled {
			continue
		}
		f.line("")
		f.line("[Peer]")
		f.line("# client:%s", p.Name)
		f.line("PublicKey = %s", p.PublicKey)
		if p.PresharedKey != "" {
			f.line("PresharedKey = %s", p.PresharedKey)
		}
		f.line("AllowedIPs = %s", p.hostRoutes())
	}
	return f.text()
}

// ClientConfig is the file a user imports into their WireGuard app.
func (i Interface) ClientConfig(p Peer, privateKey string) (string, error) {
	var f configFile
	f.line("# %s · %s", p.Name, i.Name)
	f.line("[Interface]")
	f.line("PrivateKey = %s", privateKey)
	f.line("Address = %s", p.hostRoutes())
	if len(i.DNS) > 0 {
		f.line("DNS = %s", joinAddrs(i.DNS))
	}
	f.line("")
	f.line("[Peer]")
	f.line("PublicKey = %s", i.PublicKey)
	if p.PresharedKey != "" {
		f.line("PresharedKey = %s", p.PresharedKey)
	}
	endpoint := i.Endpoint
	if a, err := netip.ParseAddr(endpoint); err == nil && a.Is6() {
		endpoint = "[" + endpoint + "]"
	}
	f.line("Endpoint = %s:%d", endpoint, i.ListenPort)
	f.line("AllowedIPs = %s", joinAddrs(i.Routes))
	f.line("PersistentKeepalive = 25")
	return f.text()
}

// PeerStatus is what `wg show <interface> dump` says about one peer. Keys other than the public
// one are not kept.
type PeerStatus struct {
	PublicKey     string     `json:"publicKey"`
	Endpoint      string     `json:"endpoint,omitempty"`
	AllowedIPs    string     `json:"allowedIps,omitempty"`
	LastHandshake *time.Time `json:"lastHandshake"`
	Received      int64      `json:"received"`
	Sent          int64      `json:"sent"`
}

// ParseDump reads the peer lines of `wg show <interface> dump`. The first line describes the
// interface itself and holds its private key, so it is skipped.
func ParseDump(text string) []PeerStatus {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	var peers []PeerStatus
	for _, line := range lines[min(1, len(lines)):] {
		f := strings.Split(line, "\t")
		if len(f) < 8 {
			continue
		}
		s := PeerStatus{PublicKey: f[0], AllowedIPs: f[3]}
		if f[2] != "(none)" {
			s.Endpoint = f[2]
		}
		if sec, _ := strconv.ParseInt(f[4], 10, 64); sec > 0 {
			at := time.Unix(sec, 0).UTC()
			s.LastHandshake = &at
		}
		s.Received, _ = strconv.ParseInt(f[5], 10, 64)
		s.Sent, _ = strconv.ParseInt(f[6], 10, 64)
		peers = append(peers, s)
	}
	return peers
}
