// Package netcfg decides which address the panel listens on: the -listen option, or the choice made
// on the settings page. A choice made in the browser must be confirmed from the new address, or it
// is taken back, so nobody locks themselves out.
package netcfg

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"owohost/internal/i18n"
)

const (
	// Auto listens on this host's LAN IPv4 address, or on the loopback without one.
	Auto = "auto"
	// ConfirmWithin is how long a new address has to be confirmed.
	ConfirmWithin = 90 * time.Second
	// MaxAddresses is how many addresses the panel listens on at once.
	MaxAddresses = 4
	loopback     = "127.0.0.1"
	fileName     = "listen.json"
)

// Split reads a listen value: one address, or several separated by commas. Each is returned in
// its canonical form, without repeats; anything that is not an IP address is left as it is, for
// Check to refuse.
func Split(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if ip := net.ParseIP(part); ip != nil {
			part = ip.String()
		}
		if part != "" && !slices.Contains(out, part) {
			out = append(out, part)
		}
	}
	return out
}

// Join writes addresses as a listen value.
func Join(addresses []string) string { return strings.Join(addresses, ",") }

// Check says whether value is "auto" or one to MaxAddresses addresses of this machine or the LAN.
// The panel never listens on a public address, whoever asks: it must not be reachable from the
// internet.
func Check(value string) error {
	if value == Auto {
		return nil
	}
	list := Split(value)
	if len(list) == 0 || len(list) > MaxAddresses || slices.ContainsFunc(list, func(a string) bool { return !Allowed(a) }) {
		return i18n.Errorf("listen must be auto, or 1 to %d loopback or LAN addresses separated by commas", MaxAddresses)
	}
	return nil
}

// Allowed reports whether the panel may listen on ip: this machine only, or a private LAN address
// (RFC 1918, IPv6 ULA). Public, link-local and "all addresses" are refused.
func Allowed(ip string) bool {
	a := net.ParseIP(ip)
	return a != nil && (a.IsLoopback() || a.IsPrivate())
}

// Address is an address of this host.
type Address struct {
	IP        string `json:"ip"`
	Interface string `json:"interface"` // "" for the loopback
	// Public addresses can be reached from the internet unless a firewall stops it.
	Public bool `json:"public,omitempty"`
}

// HostAddresses lists the LAN and public addresses of the interfaces that are up. IPv6 addresses
// that come and go (temporary or deprecated ones) are left out.
func HostAddresses() []Address {
	var out []Address
	interfaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	unstable := unstableIPv6()
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || !n.IP.IsGlobalUnicast() || unstable[n.IP.String()] {
				continue
			}
			out = append(out, Address{n.IP.String(), i.Name, !n.IP.IsPrivate()})
		}
	}
	return out
}

// Candidates lists what the panel may listen on: the loopback and the LAN addresses.
func Candidates() []Address {
	lan := slices.DeleteFunc(HostAddresses(), func(a Address) bool { return a.Public })
	return append([]Address{{IP: loopback}}, lan...)
}

// routeSource is the address this host would send from to reach target; "" without a route.
func routeSource(network, target string) string {
	// Connecting a UDP socket sends nothing; it only picks the address the route would use.
	c, err := net.Dial(network, target)
	if err != nil {
		return ""
	}
	defer c.Close()
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return a.IP.String()
	}
	return ""
}

// pick is what "auto" chooses among found: the LAN IPv4 address the default route sends from, else
// the first LAN IPv4 address, else the loopback. IPv6 is never chosen by itself.
func pick(found []Address, route4 string) string {
	first := ""
	for _, a := range found {
		ip := net.ParseIP(a.IP)
		if a.IP == loopback || a.Public || ip == nil || ip.To4() == nil || !ip.IsPrivate() {
			continue
		}
		if a.IP == route4 {
			return a.IP
		}
		if first == "" {
			first = a.IP
		}
	}
	if first != "" {
		return first
	}
	return loopback
}

// RouteSource4 is the address the IPv4 default route sends from; "" without one.
func RouteSource4() string { return routeSource("udp4", "192.0.2.1:9") }

// Default is what "auto" stands for.
func Default() string { return pick(Candidates(), RouteSource4()) }

// Choice is the addresses picked on the settings page, kept in the data directory.
type Choice struct {
	Address string `json:"address"`        // a listen value: one address or several, separated by commas
	Port    int    `json:"port,omitempty"` // 0 keeps -port
	// Base and BasePort are the -listen and -port values the choice was made under. When the
	// command line changes, it wins. A choice from before ports could be picked has no BasePort.
	Base     string `json:"base"`
	BasePort int    `json:"basePort,omitempty"`
	// Until ConfirmBy passes, the choice is on trial; RevertTo and RevertPort are the choice
	// before it, "" for none.
	ConfirmBy  time.Time `json:"confirmBy,omitzero"`
	RevertTo   string    `json:"revertTo,omitempty"`
	RevertPort int       `json:"revertPort,omitempty"`
}

// madeUnder says whether the choice still belongs to these command-line values.
func (c Choice) madeUnder(listen string, port int) bool {
	return c.Base == listen && (c.BasePort == 0 || c.BasePort == port)
}

func (c Choice) Pending() bool { return !c.ConfirmBy.IsZero() }

// Store is listen.json in the data directory.
type Store struct{ path string }

func Open(dataDir string) Store { return Store{filepath.Join(dataDir, fileName)} }

// Load returns the choice, or nil without one. A damaged file counts as none.
func (s Store) Load() *Choice {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil
	}
	var c Choice
	if json.Unmarshal(data, &c) != nil || Check(c.Address) != nil || slices.ContainsFunc(Split(c.Address), func(a string) bool { return !Allowed(a) }) {
		return nil
	}
	return &c
}

func (s Store) save(c Choice) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, s.path)
}

// Forget drops the choice, so -listen applies again.
func (s Store) Forget() error {
	err := os.Remove(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Try records address and port as the new choice, to be confirmed before now+ConfirmWithin.
// base and basePort are the command line's -listen and -port.
func (s Store) Try(address string, port int, base string, basePort int, now time.Time) (Choice, error) {
	previous, previousPort := "", 0
	if c := s.Load(); c != nil && c.madeUnder(base, basePort) {
		previous, previousPort = c.Address, c.Port
		if c.Pending() {
			previous, previousPort = c.RevertTo, c.RevertPort // the last confirmed one, not another trial
		}
	}
	c := Choice{Address: address, Port: port, Base: base, BasePort: basePort, ConfirmBy: now.Add(ConfirmWithin), RevertTo: previous, RevertPort: previousPort}
	return c, s.save(c)
}

// Confirm keeps the choice on trial.
func (s Store) Confirm() error {
	c := s.Load()
	if c == nil {
		return nil
	}
	c.ConfirmBy, c.RevertTo, c.RevertPort = time.Time{}, "", 0
	return s.save(*c)
}

// Revert takes back a choice on trial.
func (s Store) Revert() error {
	c := s.Load()
	if c == nil || !c.Pending() {
		return nil
	}
	if c.RevertTo == "" {
		return s.Forget()
	}
	return s.save(Choice{Address: c.RevertTo, Port: c.RevertPort, Base: c.Base, BasePort: c.BasePort})
}

// Effective is the listen value and port the panel uses for the command line's -listen and -port,
// with "auto" resolved. A choice made under other values, or one whose trial ran out, does not
// count. usable says whether a chosen address and port can be used now; a choice with an address
// that cannot falls back to the command line.
func (s Store) Effective(listen string, port int, now time.Time, usable func(string, int) bool) (string, int) {
	if c := s.Load(); c != nil && c.madeUnder(listen, port) {
		address, chosen := c.Address, c.Port
		if c.Pending() && now.After(c.ConfirmBy) {
			address, chosen = c.RevertTo, c.RevertPort
		}
		if chosen == 0 {
			chosen = port
		}
		if address != "" && Check(address) == nil && !slices.ContainsFunc(Split(address), func(a string) bool { return usable != nil && !usable(a, chosen) }) {
			return Join(Split(address)), chosen
		}
	}
	if listen == Auto {
		return Default(), port
	}
	return Join(Split(listen)), port
}
