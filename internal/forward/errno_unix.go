//go:build !windows

package forward

import "syscall"

const (
	errRefused   = syscall.ECONNREFUSED
	errInUse     = syscall.EADDRINUSE
	errAccess    = syscall.EACCES
	errNoAddress = syscall.EADDRNOTAVAIL
)
