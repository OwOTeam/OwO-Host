// Package vmstats samples how much processor time each running VM uses on this host.
// The reading comes from the host process that runs the VM, so it is the host's view.
package vmstats

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

const (
	interval = 2 * time.Second
	window   = 5 * time.Minute
)

// Reasons a series can be empty.
const (
	ReasonNotRunning  = "notRunning"
	ReasonUnsupported = "unsupported"
	ReasonUnavailable = "unavailable"
)

var (
	ErrNotRunning  = errors.New("no process found for this VM")
	ErrUnsupported = errors.New("reading process time is not supported here")
	ErrUnavailable = errors.New("process time could not be read")
)

// Reading is the total processor time a VM process has used. Instance changes when
// the VM is stopped and started again, so the next sample starts a new baseline.
type Reading struct {
	Seconds  float64
	Instance string
}

// Source finds the process that runs the VM with this configuration file and reads it.
type Source interface {
	CPUTime(path string) (Reading, error)
}

// Machine is what the sampler needs to know about one VM.
type Machine struct {
	ID, Path string
	VCPUs    int
	Running  bool
}

type Point struct {
	At  time.Time `json:"at"`
	CPU float64   `json:"cpu"`
}

// Series is the last five minutes of CPU use, as a percentage of the VM's vCPUs.
type Series struct {
	Available bool    `json:"available"`
	Reason    string  `json:"reason,omitempty"`
	VCPUs     int     `json:"vcpus"`
	Points    []Point `json:"points"`
}

type track struct {
	prev     Reading
	prevAt   time.Time
	hasPrev  bool
	points   []Point
	reason   string
	reported string
}

type Sampler struct {
	source   Source
	machines func() []Machine

	mu     sync.RWMutex
	tracks map[string]*track
}

func New(source Source, machines func() []Machine) *Sampler {
	return &Sampler{source: source, machines: machines, tracks: map[string]*track{}}
}

// Sample reads every running VM once. Stopped or removed VMs lose their history.
func (s *Sampler) Sample(now time.Time) {
	list := s.machines()
	s.mu.Lock()
	defer s.mu.Unlock()
	live := map[string]bool{}
	for _, m := range list {
		if !m.Running {
			continue
		}
		live[m.ID] = true
		t := s.tracks[m.ID]
		if t == nil {
			t = &track{}
			s.tracks[m.ID] = t
		}
		s.read(m, t, now)
	}
	for id := range s.tracks {
		if !live[id] {
			delete(s.tracks, id)
		}
	}
}

func (s *Sampler) read(m Machine, t *track, now time.Time) {
	r, err := s.source.CPUTime(m.Path)
	t.reason = ""
	switch {
	case errors.Is(err, ErrNotRunning):
		t.reason = ReasonNotRunning
	case errors.Is(err, ErrUnsupported):
		t.reason = ReasonUnsupported
	case err != nil:
		t.reason = ReasonUnavailable
	case m.VCPUs <= 0:
		t.reason = ReasonUnavailable
	}
	if t.reason != t.reported {
		t.reported = t.reason
		if err != nil && t.reason == ReasonUnavailable {
			slog.Warn("vm cpu time", "vm", m.ID, "error", err)
		}
	}
	if t.reason != "" {
		t.hasPrev, t.points = false, nil
		return
	}
	if t.hasPrev && r.Instance == t.prev.Instance && r.Seconds >= t.prev.Seconds {
		if elapsed := now.Sub(t.prevAt).Seconds(); elapsed > 0 {
			used := (r.Seconds - t.prev.Seconds) / (elapsed * float64(m.VCPUs)) * 100
			t.points = append(t.points, Point{now.UTC(), min(100, max(0, used))})
		}
	}
	t.prev, t.prevAt, t.hasPrev = r, now, true
	cut := 0
	for cut < len(t.points) && now.Sub(t.points[cut].At) >= window {
		cut++
	}
	t.points = t.points[cut:]
}

// Series returns false when the VM is not in the inventory.
func (s *Sampler) Series(id string) (Series, bool) {
	for _, m := range s.machines() {
		if m.ID != id {
			continue
		}
		s.mu.RLock()
		defer s.mu.RUnlock()
		out := Series{VCPUs: m.VCPUs, Points: []Point{}}
		t := s.tracks[id]
		switch {
		case !m.Running:
			out.Reason = ReasonNotRunning
		case t == nil:
			out.Available = true // first sample is still being taken
		case t.reason != "":
			out.Reason = t.reason
		default:
			out.Available = true
			out.Points = append(out.Points, t.points...)
		}
		return out, true
	}
	return Series{}, false
}

func (s *Sampler) Run(ctx context.Context) {
	for ctx.Err() == nil {
		s.Sample(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
