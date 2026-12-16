//go:build !linux

package hostadmin

import "net"

// trusted has nothing to check where sockets carry no peer credentials; Windows relies on the
// access list of the helper's folder.
func trusted(net.Conn) error { return nil }
