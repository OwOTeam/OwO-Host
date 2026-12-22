package inventory

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"owohost/internal/rescue"
)

// Machine is one registered virtual machine. Name is what Workstation shows (its displayName);
// File is the .vmx file name without extension, the name the panel used before machines could be
// renamed. Protection matches either, so renaming never drops it.
type Machine struct {
	ID, Name, File, Path, Power string
	CPU, Memory                 *int
	Partial                     bool
}
type Reader interface {
	Read(context.Context) ([]Machine, string)
}
type Snapshot struct {
	Source, Status string
	Updated        time.Time
	Machines       []Machine
}
type Monitor struct {
	mu     sync.RWMutex
	snap   Snapshot
	reader Reader
}

func New(source string, r Reader) *Monitor {
	status := "loading"
	if source == "none" {
		status = "unconfigured"
	}
	return &Monitor{snap: Snapshot{Source: source, Status: status}, reader: r}
}
func (m *Monitor) Snapshot() Snapshot { m.mu.RLock(); defer m.mu.RUnlock(); return m.snap }
func (m *Monitor) Refresh(ctx context.Context) {
	rows, status := m.reader.Read(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.snap.Status != status {
		slog.Info("inventory status", "source", m.snap.Source, "status", status)
	}
	m.snap.Status = status
	if status == "connected" || status == "partial" {
		m.snap.Machines = rows
		m.snap.Updated = time.Now().UTC()
	}
}
func (m *Monitor) Run(ctx context.Context) {
	if m.reader == nil {
		return
	}
	for ctx.Err() == nil {
		rescue.Do("machine list", func() { m.Refresh(ctx) })
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}
