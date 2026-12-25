package peer

import (
	"cmp"
	"context"
	"encoding/json"
	"net"
	"net/url"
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
// other side will see, so a mismatch ends the pairing before the code is sent.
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
	// found is by address and fingerprint: two panels that claim one address are both listed.
	found map[[2]string]heard
}

type heard struct {
	Found
	from string // who sent it
}

const (
	maxFound = 64
	perHost  = 4 // a host runs one panel; the rest leaves room for restarts on another port
)

func NewDiscovery(s *Store) *Discovery {
	return &Discovery{store: s, found: map[[2]string]heard{}}
}

// Found lists the panels heard in the last minute that are not paired yet and are not this one.
func (d *Discovery) Found(now time.Time) []Found {
	views, _ := d.store.List()
	_, own := d.store.opt.Self()
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []Found{}
	for key, f := range d.found {
		if now.Sub(f.Seen) > time.Minute {
			delete(d.found, key)
			continue
		}
		paired := slices.ContainsFunc(views, func(v View) bool { return v.Fingerprint == f.Fingerprint })
		if !paired && f.Fingerprint != own {
			out = append(out, f.Found)
		}
	}
	slices.SortFunc(out, func(a, b Found) int { return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.URL, b.URL)) })
	return out
}

// onLAN says whether address is what a panel announces: https://, a private address and a port.
func onLAN(address string) bool {
	u, err := url.Parse(address)
	return err == nil && Origin(address) == address && net.ParseIP(u.Hostname()).IsPrivate()
}

// hear records one datagram if it is a well-formed announcement that came from the LAN and leads
// there. A full list drops the one not heard for the longest; one sender cannot fill it.
func (d *Discovery) hear(data []byte, from net.IP, now time.Time) {
	if !from.IsPrivate() {
		return
	}
	var b Beacon
	if json.Unmarshal(data, &b) != nil || b.OwOHost != 1 || !validName(b.Name) ||
		len(b.URL) > 200 || !onLAN(b.URL) || len(b.Fingerprint) != 64 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	key, sender := [2]string{b.URL, b.Fingerprint}, from.String()
	if _, known := d.found[key]; !known {
		if d.count(sender) >= perHost {
			d.dropOldest(sender)
		} else if len(d.found) >= maxFound {
			d.dropOldest("")
		}
	}
	d.found[key] = heard{Found{b, now}, sender}
}

func (d *Discovery) count(sender string) (n int) {
	for _, f := range d.found {
		if f.from == sender {
			n++
		}
	}
	return n
}

// dropOldest removes what was not heard for the longest, from one sender or, with "", from any.
func (d *Discovery) dropOldest(sender string) {
	var oldest [2]string
	var at time.Time
	for key, f := range d.found {
		if (sender == "" || f.from == sender) && (at.IsZero() || f.Seen.Before(at)) {
			oldest, at = key, f.Seen
		}
	}
	delete(d.found, oldest)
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
			n, from, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			rescue.Do("node discovery", func() { d.hear(buf[:n], from.IP, time.Now()) })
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
