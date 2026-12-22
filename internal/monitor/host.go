package monitor

import (
	"context"
	"owohost/internal/host"
	"owohost/internal/rescue"
	"sync"
	"time"
)

type Snapshot struct {
	SchemaVersion int              `json:"schemaVersion"`
	Host          host.Identity    `json:"host"`
	History       []host.Point     `json:"history"`
	Interfaces    []host.Interface `json:"interfaces"`
	Storage       *host.Storage    `json:"storage"`
}

// A view and its notification channel belong to the same revision.
type Monitor struct {
	mu       sync.Mutex
	snapshot Snapshot
	changed  chan struct{}
}

func New(id host.Identity) *Monitor {
	return &Monitor{snapshot: Snapshot{SchemaVersion: 1, Host: id, History: []host.Point{}}, changed: make(chan struct{})}
}
func (m *Monitor) View() (Snapshot, <-chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshot, m.changed
}
func (m *Monitor) update(change func(*Snapshot)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change(&m.snapshot)
	close(m.changed)
	m.changed = make(chan struct{})
}
func window(history []host.Point, p host.Point) []host.Point {
	cutoff := p.At.Add(-5 * time.Minute)
	for len(history) > 0 && history[0].At.Before(cutoff) {
		history = history[1:]
	}
	// Published slices are immutable while subscribers encode them.
	result := make([]host.Point, len(history)+1)
	copy(result, history)
	result[len(history)] = p
	return result
}
func every(ctx context.Context, period time.Duration, sample func()) {
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	for ctx.Err() == nil {
		rescue.Do("host monitor", sample)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (m *Monitor) Run(ctx context.Context) {
	var disks host.DiskSampler
	go every(ctx, 5*time.Second, func() {
		storage := host.ReadStorage(ctx)
		disks.Fill(ctx, &storage)
		m.update(func(s *Snapshot) { s.Storage = &storage })
	})
	var sampler host.Sampler
	every(ctx, 2*time.Second, func() {
		p, links := sampler.Read(ctx)
		m.update(func(s *Snapshot) { s.History = window(s.History, p); s.Interfaces = links })
	})
}
