package netcfg

import (
	"os"
	"path/filepath"
	"strings"
)

// virtual says whether an interface exists only inside this host: VMware's and Docker's networks,
// VPN tunnels. A bridge, bond or VLAN on top of a network card leads to the LAN like the card.
func virtual(name string) bool { return !onCard("/sys/class/net", name) }

func onCard(sys, name string) bool {
	dir := filepath.Join(sys, name)
	if _, err := os.Stat(filepath.Join(dir, "device")); err == nil {
		return true
	}
	below, _ := filepath.Glob(filepath.Join(dir, "lower_*"))
	for _, link := range below {
		if onCard(sys, strings.TrimPrefix(filepath.Base(link), "lower_")) {
			return true
		}
	}
	return false
}
