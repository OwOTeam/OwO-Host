//go:build !linux

// Package peercred tells who is on the other end of a Unix socket.
package peercred

import (
	"errors"
	"net"
)

// UID works on Linux only.
func UID(net.Conn) (int, error) { return -1, errors.New("only on Linux") }
