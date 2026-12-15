//go:build !linux

package agent

import (
	"errors"
	"net"
)

// The helper runs on Linux only; elsewhere no connection is accepted.
func peerUID(net.Conn) (int, error) { return -1, errors.New("only on Linux") }
