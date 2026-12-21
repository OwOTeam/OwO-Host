package netcfg

import (
	"bufio"
	"net"
	"os"
	"strconv"
	"strings"
)

// IPv6 address flags in /proc/net/if_inet6 (linux/if_addr.h).
const (
	flagTemporary  = 0x01
	flagDADFailed  = 0x08
	flagDeprecated = 0x20
	flagTentative  = 0x40
)

// unstableIPv6 lists the IPv6 addresses that come and go: privacy addresses that change every day,
// and ones being given up or not yet confirmed. The panel must not stay bound to them.
func unstableIPv6() map[string]bool {
	out := map[string]bool{}
	f, err := os.Open("/proc/net/if_inet6")
	if err != nil {
		return out
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) < 5 || len(fields[0]) != 32 {
			continue
		}
		flags, err := strconv.ParseUint(fields[4], 16, 32)
		if err != nil || flags&(flagTemporary|flagDADFailed|flagDeprecated|flagTentative) == 0 {
			continue
		}
		raw := make(net.IP, 16)
		for i := range raw {
			b, _ := strconv.ParseUint(fields[0][2*i:2*i+2], 16, 8)
			raw[i] = byte(b)
		}
		out[raw.String()] = true
	}
	return out
}
