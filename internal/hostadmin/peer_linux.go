package hostadmin

import (
	"fmt"
	"net"
	"os"

	"owohost/internal/peercred"
)

// trusted checks who answers on the helper's socket: root, or this very user (as in tests). Anyone
// else could pretend to check passwords, so the panel does not talk to them.
func trusted(c net.Conn) error {
	if _, ok := c.(*net.UnixConn); !ok {
		return nil
	}
	uid, err := peercred.UID(c)
	if err != nil {
		return err
	}
	if uid != 0 && uid != os.Getuid() {
		return fmt.Errorf("the helper socket belongs to user %d, not root", uid)
	}
	return nil
}
