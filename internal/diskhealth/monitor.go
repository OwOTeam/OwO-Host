package diskhealth

import (
	"context"
	"slices"
	"sync"
	"time"

	"owohost/internal/rescue"
)

const (
	interval = 5 * time.Minute
	retry    = time.Minute // while the helper does not answer
)

// View is the last report. Code says why there is none: the helper's error code.
type View struct {
	Code      string    `json:"code"`
	Installed bool      `json:"installed"`
	At        time.Time `json:"at,omitzero"`
	Disks     []Disk    `json:"disks"`
}

// Monitor asks for a report now and then.
type Monitor struct {
	read func(context.Context) (Report, string)
	now  func() time.Time

	mu   sync.Mutex
	view View
}

// NewMonitor takes the function that asks the helper; its second result is an error code.
func NewMonitor(read func(context.Context) (Report, string)) *Monitor {
	return &Monitor{read: read, now: time.Now, view: View{Code: "loading", Disks: []Disk{}}}
}

func (m *Monitor) View() View {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.view
}

// Refresh reads once and reports whether the helper answered.
func (m *Monitor) Refresh(ctx context.Context) bool {
	report, code := m.read(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	if code != "" {
		m.view.Code = code // what was read before stays
		return false
	}
	for i, d := range report.Disks {
		if !d.Standby {
			continue
		}
		// A sleeping drive says nothing new; its last values still hold.
		if j := slices.IndexFunc(m.view.Disks, func(o Disk) bool { return o.Device == d.Device && o.Serial != "" }); j >= 0 {
			report.Disks[i] = m.view.Disks[j]
			report.Disks[i].Standby, report.Disks[i].Temperature = true, nil
			report.Disks[i].Problems = slices.DeleteFunc(slices.Clone(report.Disks[i].Problems), func(p string) bool { return p == ProblemHot })
		}
	}
	if report.Disks == nil {
		report.Disks = []Disk{}
	}
	m.view = View{Installed: report.Installed, At: m.now().UTC(), Disks: report.Disks}
	return true
}

func (m *Monitor) Run(ctx context.Context) {
	for ctx.Err() == nil {
		pause := retry
		rescue.Do("drive health", func() {
			if m.Refresh(ctx) {
				pause = interval
			}
		})
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
}
