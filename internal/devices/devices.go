package devices

import (
	"context"
	"errors"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"time"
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
type Monitor struct {
	mu      sync.Mutex
	snap    Snapshot
	changed chan struct{}
}

func New() *Monitor {
	empty := Group{Rows: []Device{}, Status: "loading"}
	return &Monitor{snap: Snapshot{1, empty, empty}, changed: make(chan struct{})}
}
func (m *Monitor) View() (Snapshot, <-chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snap, m.changed
}
func (m *Monitor) publish(bus string, rows []Device, err error) {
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
		go func() { rows, err := read(scan, bus); done <- result{rows, err} }()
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
