package host

import (
	"net"
	"strconv"
	"sync"
	"time"
)

// CockpitPort is where Cockpit's web console listens by default.
const CockpitPort = 9090

// Cockpit finds the Cockpit web console on this host, so the panel can link to it instead of
// doing package updates and the like itself. It only checks that the port answers.
type Cockpit struct {
	Host func() string // the address browsers reach this host at; "" for none
	Dial func(address string) bool

	mu      sync.Mutex
	checked time.Time
	up      bool
}

func dialable(address string) bool {
	c, err := net.DialTimeout("tcp", address, 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// URL is the console's address, or "" when nothing answers. The answer is kept for 15 seconds,
// so a fresh install shows up soon.
func (c *Cockpit) URL() string {
	here := c.Host()
	if here == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.checked) > 15*time.Second {
		dial := c.Dial
		if dial == nil {
			dial = dialable
		}
		c.up, c.checked = dial(net.JoinHostPort(here, strconv.Itoa(CockpitPort))), time.Now()
	}
	if !c.up {
		return ""
	}
	return "https://" + net.JoinHostPort(here, strconv.Itoa(CockpitPort)) + "/"
}
