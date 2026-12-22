package peer

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"owohost/internal/rescue"
)

// DiscoveryPort is the UDP port panels announce themselves on.
const DiscoveryPort = 8781

// Beacon is one announcement. It carries nothing secret: who and where, and the certificate the
// other side will see, so a mismatch shows before pairing.
type Beacon struct {
	OwOHost     int    `json:"owohost"` // always 1
	Name        string `json:"name"`
	URL         string `json:"url"`
	Fingerprint string `json:"fingerprint"`
}

// Found is a panel heard on the network.
type Found struct {
	Beacon
	Seen time.Time `json:"seen"`
}

type Discovery struct {
	store *Store
	mu    sync.Mutex
	found map[string]Found // by URL
}

func NewDiscovery(s *Store) *Discovery { return &Discovery{store: s, found: map[string]Found{}} }

// Found lists the panels heard in the last minute that are not paired yet and are not this one.
func (d *Discovery) Found(now time.Time) []Found {
	views, _ := d.store.List()
	_, own := d.store.opt.Self()
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []Found{}
	for url, f := range d.found {
		if now.Sub(f.Seen) > time.Minute {
			delete(d.found, url)
			continue
		}
		paired := slices.ContainsFunc(views, func(v View) bool { return v.Fingerprint == f.Fingerprint })
		if !paired && f.Fingerprint != own {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b Found) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// hear records one datagram if it is a well-formed announcement.
func (d *Discovery) hear(data []byte, now time.Time) {
	var b Beacon
	if json.Unmarshal(data, &b) != nil || b.OwOHost != 1 || !validName(b.Name) ||
		!strings.HasPrefix(b.URL, "https://") || len(b.URL) > 200 || len(b.Fingerprint) != 64 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.found) < 64 {
		d.found[b.URL] = Found{b, now}
	}
}

// Run listens for announcements, and announces this panel every 5 seconds while a pairing code is
// active. Until the panel has a network address it waits.
func (d *Discovery) Run(ctx context.Context) {
	for !d.store.Enabled() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: DiscoveryPort})
	if err != nil {
		return
	}
	go func() {
		<-ctx.Done()
		conn.Close()
	}()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, _, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			rescue.Do("node discovery", func() { d.hear(buf[:n], time.Now()) })
		}
	}()
	target := &net.UDPAddr{IP: net.IPv4bcast, Port: DiscoveryPort}
	for {
		if active, _ := d.store.CodeActive(time.Now()); active {
			self := d.store.Self()
			data, _ := json.Marshal(Beacon{OwOHost: 1, Name: self["name"], URL: self["url"], Fingerprint: self["fingerprint"]})
			conn.WriteToUDP(data, target)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

// Address is how other panels reach a panel listening on host and port.
func Address(host string, port int) string {
	return "https://" + net.JoinHostPort(host, strconv.Itoa(port))
}
