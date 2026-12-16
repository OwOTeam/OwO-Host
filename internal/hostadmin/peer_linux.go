package hostadmin

import (
	"fmt"
	"net"
	"os"

	"golang.org/x/sys/unix"
)

// trusted checks who answers on the helper's socket: root, or this very user (as in tests). Anyone
// else could pretend to check passwords, so the panel does not talk to them.
func trusted(c net.Conn) error {
	u, ok := c.(*net.UnixConn)
	if !ok {
		return nil
	}
	raw, err := u.SyscallConn()
	if err != nil {
		return err
	}
	var cred *unix.Ucred
	var credErr error
	if err := raw.Control(func(fd uintptr) { cred, credErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) }); err != nil {
		return err
	}
	if credErr != nil {
		return credErr
	}
	if cred.Uid != 0 && int(cred.Uid) != os.Getuid() {
		return fmt.Errorf("the helper socket belongs to user %d, not root", cred.Uid)
	}
	return nil
}
