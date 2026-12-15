package forward

import "syscall"

// Winsock has its own numbers; the syscall package's portable names never match them.
const (
	errAccess    = syscall.Errno(10013) // WSAEACCES
	errInUse     = syscall.Errno(10048) // WSAEADDRINUSE
	errNoAddress = syscall.Errno(10049) // WSAEADDRNOTAVAIL
	errRefused   = syscall.Errno(10061) // WSAECONNREFUSED
)
