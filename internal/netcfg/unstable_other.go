//go:build !linux

package netcfg

// unstableIPv6 is only known on Linux; elsewhere every address counts as stable.
func unstableIPv6() map[string]bool { return map[string]bool{} }
