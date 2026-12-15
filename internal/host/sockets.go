package host

import (
	"context"

	traffic "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

// Socket is a local port in use.
type Socket struct {
	IP      string
	Port    int
	Process string // "" when this user may not see the owner
}

// Sockets lists the ports programs listen on, for "tcp" or "udp". A udp socket counts when it is
// not connected to one peer. An unreadable table counts as empty.
func Sockets(ctx context.Context, protocol string) []Socket {
	conns, err := traffic.ConnectionsWithContext(ctx, protocol)
	if err != nil {
		return nil
	}
	var out []Socket
	for _, c := range conns {
		if (protocol == "tcp" && c.Status != "LISTEN") || (protocol == "udp" && c.Raddr.Port != 0) {
			continue
		}
		s := Socket{IP: c.Laddr.IP, Port: int(c.Laddr.Port)}
		if s.IP == "*" { // gopsutil's word for every address on some systems
			s.IP = "0.0.0.0"
		}
		if c.Pid > 0 {
			if p, err := process.NewProcessWithContext(ctx, c.Pid); err == nil {
				s.Process, _ = p.NameWithContext(ctx)
			}
		}
		out = append(out, s)
	}
	return out
}
