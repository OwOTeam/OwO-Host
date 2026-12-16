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
)

const (
	// Auto listens on this host's LAN address once a password is set, and on the loopback before.
	Auto = "auto"
	// ConfirmWithin is how long a new address has to be confirmed.
	ConfirmWithin = 90 * time.Second
	loopback      = "127.0.0.1"
	fileName      = "listen.json"
)

// Allowed reports whether the settings page may choose ip: this machine only, or a private LAN
// address. Public addresses and "all addresses" are left to the command line.
func Allowed(ip string) bool {
	a := net.ParseIP(ip)
	return a != nil && (a.IsLoopback() || a.IsPrivate())
}

// Address is one the panel could listen on.
type Address struct {
	IP        string `json:"ip"`
	Interface string `json:"interface"` // "" for the loopback
}

// Candidates lists the loopback and the private addresses of the interfaces that are up.
func Candidates() []Address {
	out := []Address{{IP: loopback}}
	interfaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.IsPrivate() {
				out = append(out, Address{n.IP.String(), i.Name})
			}
		}
	}
	return out
}

// lanAddress is the private address of the default route, else the first one; "" without any.
func lanAddress() string {
	// Connecting a UDP socket sends nothing; it only picks the address the route would use.
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		defer c.Close()
		if a, ok := c.LocalAddr().(*net.UDPAddr); ok && a.IP.IsPrivate() {
			return a.IP.String()
		}
	}
	found := Candidates()
	if i := slices.IndexFunc(found, func(a Address) bool { return a.IP != loopback && !strings.Contains(a.IP, ":") }); i >= 0 {
		return found[i].IP
	}
	return ""
}

// Default is what "auto" stands for.
func Default() string {
	if ip := lanAddress(); ip != "" {
		return ip
	}
	return loopback
}

// Choice is the address picked on the settings page, kept in the data directory.
type Choice struct {
	Address string `json:"address"`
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
	if json.Unmarshal(data, &c) != nil || !Allowed(c.Address) {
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

// Effective is the address and port the panel uses for the command line's -listen and -port. A
// choice made under other values, or one whose trial ran out, does not count. usable says whether
// a chosen address and port can be used now; a choice that cannot falls back to the command line.
func (s Store) Effective(listen string, port int, now time.Time, usable func(string, int) bool) (string, int) {
	if c := s.Load(); c != nil && c.madeUnder(listen, port) {
		address, chosen := c.Address, c.Port
		if c.Pending() && now.After(c.ConfirmBy) {
			address, chosen = c.RevertTo, c.RevertPort
		}
		if chosen == 0 {
			chosen = port
		}
		if net.ParseIP(address) != nil && (usable == nil || usable(address, chosen)) {
			return address, chosen
		}
	}
	if listen == Auto {
		return Default(), port
	}
	return listen, port
}
