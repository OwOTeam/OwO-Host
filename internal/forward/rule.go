// Package forward relays TCP and UDP ports of this host to other devices on the LAN. The panel
// itself listens and copies the data, so it needs no root rights and no firewall rules, and it
// knows every connection and how much went through.
package forward

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
)

// Codes the page turns into messages. "" means fine.
const (
	CodeInvalid       = "invalid"
	CodeListenAddress = "listenAddress" // not an address the page may offer
	CodeTargetAddress = "targetAddress" // not a private address
	CodeOwnAddress    = "ownAddress"    // the target is this host
	CodeDuplicate     = "duplicate"     // another rule has the port
	CodePortInUse     = "portInUse"
	CodePrivilege     = "needsPrivilege"
	CodeNoAddress     = "addressMissing" // the host does not have the listen address now
	CodeListenFailed  = "listenFailed"
	CodeClosed        = "targetClosed" // answered: nothing listens there
	CodeUnreachable   = "targetUnreachable"
	CodeUnknown       = "targetUnknown" // UDP: no answer proves nothing
	CodeTooMany       = "tooMany"
	CodeNotFound      = "notFound"
	CodeSaveFailed    = "saveFailed"
)

const maxName = 60

// Rule forwards one port. ListenIP 0.0.0.0 means every IPv4 address of the host.
type Rule struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Protocol   string `json:"protocol"` // "tcp" or "udp"
	ListenIP   string `json:"listenIp"`
	ListenPort int    `json:"listenPort"`
	TargetIP   string `json:"targetIp"`
	TargetPort int    `json:"targetPort"`
	Enabled    bool   `json:"enabled"`
}

func (r Rule) listen() string { return net.JoinHostPort(r.ListenIP, strconv.Itoa(r.ListenPort)) }
func (r Rule) target() string { return net.JoinHostPort(r.TargetIP, strconv.Itoa(r.TargetPort)) }

// String names the rule in the journal, such as "tcp 192.168.0.5:8080 → 192.168.0.20:80".
func (r Rule) String() string { return r.Protocol + " " + r.listen() + " → " + r.target() }

// network is the protocol with the address family, so 0.0.0.0 never turns into IPv6 as well.
func (r Rule) network() string {
	if ip, err := netip.ParseAddr(r.ListenIP); err == nil && ip.Is6() {
		return r.Protocol + "6"
	}
	return r.Protocol + "4"
}

// overlaps reports whether two rules want the same port on a shared address.
func (r Rule) overlaps(o Rule) bool {
	return r.Protocol == o.Protocol && r.ListenPort == o.ListenPort && sharesAddress(r.ListenIP, o.ListenIP)
}

func sharesAddress(a, b string) bool {
	x, errX := netip.ParseAddr(a)
	y, errY := netip.ParseAddr(b)
	if errX != nil || errY != nil || x.Is4() != y.Is4() {
		return false
	}
	return x == y || x.IsUnspecified() || y.IsUnspecified()
}

// normalize tidies the rule and checks everything that does not depend on this host.
func (r *Rule) normalize() string {
	r.Name = strings.TrimSpace(r.Name)
	listen, err := netip.ParseAddr(strings.TrimSpace(r.ListenIP))
	if err != nil || listen.Zone() != "" {
		return CodeListenAddress
	}
	target, err := netip.ParseAddr(strings.TrimSpace(r.TargetIP))
	if err != nil || target.Zone() != "" {
		return CodeTargetAddress
	}
	r.ListenIP, r.TargetIP = listen.Unmap().String(), target.Unmap().String()
	if (r.Protocol != "tcp" && r.Protocol != "udp") || !validPort(r.ListenPort) || !validPort(r.TargetPort) ||
		len([]rune(r.Name)) > maxName || strings.ContainsFunc(r.Name, unicode.IsControl) {
		return CodeInvalid
	}
	return ""
}

func validPort(p int) bool { return p >= 1 && p <= 65535 }

// CheckListen accepts the addresses the page offers: the loopback, private ones and all of IPv4.
func CheckListen(ip netip.Addr) string {
	if ip.IsLoopback() || ip.IsPrivate() || ip == netip.IPv4Unspecified() {
		return ""
	}
	return CodeListenAddress
}

// CheckTarget accepts another device on the LAN. This host's own addresses are refused: a forward
// to itself would pass rules that look at the source, or feed itself.
func CheckTarget(ip netip.Addr, own []netip.Prefix) string {
	if !ip.IsPrivate() {
		return CodeTargetAddress
	}
	for _, p := range own {
		if p.Addr() == ip {
			return CodeOwnAddress
		}
		// The first and last address of a connected IPv4 network are no devices; /31 and /32 have none.
		if ip.Is4() && p.Addr().Is4() && p.Bits() < 31 && p.Contains(ip) && (ip == p.Masked().Addr() || ip == broadcast(p)) {
			return CodeTargetAddress
		}
	}
	return ""
}

func broadcast(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().As4()
	for i := p.Bits(); i < 32; i++ {
		b[i/8] |= 1 << (7 - i%8)
	}
	return netip.AddrFrom4(b)
}

// ownAddresses are this host's addresses with their networks.
func ownAddresses() []netip.Prefix {
	var out []netip.Prefix
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok {
				bits, _ := n.Mask.Size()
				out = append(out, netip.PrefixFrom(ip.Unmap(), bits))
			}
		}
	}
	return out
}
