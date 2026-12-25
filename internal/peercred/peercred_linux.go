// Package peercred tells who is on the other end of a Unix socket.
package peercred

import (
	"errors"
	"net"

	"golang.org/x/sys/unix"
)

// UID is the user id of the process on the other end, from SO_PEERCRED. For a connection made to a
// listening socket it is the user who opened that socket.
func UID(c net.Conn) (int, error) {
	u, ok := c.(*net.UnixConn)
	if !ok {
		return -1, errors.New("not a unix socket")
	}
	raw, err := u.SyscallConn()
	if err != nil {
		return -1, err
	}
	var cred *unix.Ucred
	var credErr error
	if err := raw.Control(func(fd uintptr) { cred, credErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) }); err != nil {
		return -1, err
	}
	if credErr != nil {
		return -1, credErr
	}
	return int(cred.Uid), nil
}
