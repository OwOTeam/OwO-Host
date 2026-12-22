package devices

import (
	"context"
	"errors"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"time"

	"owohost/internal/rescue"
)

type Device struct {
	ID           string `json:"id"`
	Bus          string `json:"bus"`
	Name         string `json:"name,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	VendorID     string `json:"vendorId,omitempty"`
	ProductID    string `json:"productId,omitempty"`
	Kind         string `json:"kind,omitempty"` // "display" for graphics cards
	Permission   bool   `json:"permission,omitempty"`
}
type Group struct {
	Rows    []Device   `json:"rows"`
	Status  string     `json:"status"`
	Updated *time.Time `json:"updatedAt"`
}
type Snapshot struct {
	SchemaVersion int   `json:"schemaVersion"`
	USB           Group `json:"usb"`
	PCI           Group `json:"pci"`
}

// Change is a USB device that came or went between two readable scans.
type Change struct {
	Seq    int64     `json:"seq"`
	Kind   string    `json:"kind"` // "added" or "removed"
	At     time.Time `json:"at"`
	Device Device    `json:"device"`
}

// keepChanges is how many recent changes a page that polls now and then can still catch up on.
const keepChanges = 50

type Monitor struct {
	// OnUSB hears every change, outside the lock; set it before Run.
	OnUSB func(Change)

	mu      sync.Mutex
	snap    Snapshot
	changed chan struct{}
	usb     map[string]Device // the last readable USB list; nil until the first one
	seq     int64
	recent  []Change
}

func New() *Monitor {
	empty := Group{Rows: []Device{}, Status: "loading"}
	// Numbers continue from the start time, so a page that saw the last process's numbers does not
	// mistake the new ones for old.
	return &Monitor{snap: Snapshot{1, empty, empty}, changed: make(chan struct{}), seq: time.Now().UnixMilli()}
}

// Changes returns the USB changes after seq, oldest first, and the newest number.
func (m *Monitor) Changes(after int64) (latest int64, out []Change) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out = []Change{}
	for _, c := range m.recent {
		if c.Seq > after {
			out = append(out, c)
		}
	}
	return m.seq, out
}

// identity tells two devices on one port apart: a different stick in the same socket is a change.
func identity(d Device) string { return d.ID + "|" + d.VendorID + ":" + d.ProductID }

// track compares a readable USB list with the last one. The first list is only remembered, so a
// restart does not announce every device. The caller holds m.mu.
func (m *Monitor) track(rows []Device, now time.Time) []Change {
	next := make(map[string]Device, len(rows))
	for _, d := range rows {
		next[identity(d)] = d
	}
	last := m.usb
	m.usb = next
	if last == nil {
		return nil
	}
	var out []Change
	note := func(kind string, d Device) {
		m.seq++
		out = append(out, Change{Seq: m.seq, Kind: kind, At: now, Device: d})
	}
	for _, d := range rows {
		if _, ok := last[identity(d)]; !ok {
			note("added", d)
		}
	}
	gone := make([]Device, 0)
	for key, d := range last {
		if _, ok := next[key]; !ok {
			gone = append(gone, d)
		}
	}
	sort.Slice(gone, func(i, j int) bool { return gone[i].ID < gone[j].ID })
	for _, d := range gone {
		note("removed", d)
	}
	m.recent = append(m.recent, out...)
	if len(m.recent) > keepChanges {
		m.recent = m.recent[len(m.recent)-keepChanges:]
	}
	return out
}
func (m *Monitor) View() (Snapshot, <-chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snap, m.changed
}

// Publish records one scan of a bus. Run calls it; other packages' tests feed it their own rows.
func (m *Monitor) Publish(bus string, rows []Device, err error) { m.publish(bus, rows, err) }

func (m *Monitor) publish(bus string, rows []Device, err error) {
	var news []Change
	defer func() {
		for _, c := range news {
			if m.OnUSB != nil {
				m.OnUSB(c)
			}
		}
	}()
	m.mu.Lock()
	defer m.mu.Unlock()
	g := &m.snap.USB
	if bus == "pci" {
		g = &m.snap.PCI
	}
	switch {
	case errors.Is(err, fs.ErrPermission):
		g.Status = "denied"
	case errors.Is(err, fs.ErrNotExist):
		g.Status = "unavailable"
	case errors.Is(err, context.DeadlineExceeded):
		g.Status = "timeout"
	case err != nil:
		g.Status = "error"
	default:
		g.Status = "ready"
		sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
		for _, row := range rows {
			if row.Permission {
				g.Status = "partial"
				break
			}
		}
		now := time.Now().UTC()
		g.Updated = &now
		g.Rows = rows
		if bus == "usb" {
			news = m.track(rows, now)
		}
	}
	close(m.changed)
	m.changed = make(chan struct{})
}

type reader func(context.Context, string) ([]Device, error)
type result struct {
	rows []Device
	err  error
}

func (m *Monitor) watch(ctx context.Context, bus string, read reader, period, limit time.Duration) {
	ticks := time.NewTicker(period)
	defer ticks.Stop()
	for ctx.Err() == nil {
		scan, cancel := context.WithTimeout(ctx, limit)
		done := make(chan result, 1)
		go func() {
			r := result{err: errors.New("the scan failed")}
			rescue.Do("devices "+bus, func() { r.rows, r.err = read(scan, bus) })
			done <- r
		}()
		select {
		case r := <-done:
			m.publish(bus, r.rows, r.err)
		case <-scan.Done():
			if ctx.Err() != nil {
				cancel()
				return
			}
			m.publish(bus, nil, scan.Err())
			// A slow OS call must finish before we start another scan on this bus.
			select {
			case <-done:
			case <-ctx.Done():
				cancel()
				return
			}
		}
		cancel()
		select {
		case <-ticks.C:
		case <-ctx.Done():
			return
		}
	}
}
func (m *Monitor) Run(ctx context.Context) {
	go m.watch(ctx, "usb", enumerate, 5*time.Second, 4*time.Second)
	m.watch(ctx, "pci", enumerate, 5*time.Second, 4*time.Second)
}
func hexID(value string) string { return strings.ToUpper(strings.TrimPrefix(value, "0x")) }
