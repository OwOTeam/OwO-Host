//go:build !linux && !windows

package vmrestaccount

func Restart() bool { return false }
