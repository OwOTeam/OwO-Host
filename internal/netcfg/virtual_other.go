//go:build !linux

package netcfg

import "strings"

// virtual says whether an interface exists only inside this host. Windows tells by the name; a
// Hyper-V switch with another name may well lead to the LAN.
func virtual(name string) bool {
	for _, prefix := range []string{"VMware Network Adapter", "VirtualBox", "vEthernet (WSL", "vEthernet (Default Switch)"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}
