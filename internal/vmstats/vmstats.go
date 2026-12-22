// Package vmstats samples what each running VM uses on this host: processor time, memory, disk and
// network. The readings come from the host process that runs the VM and from the host's virtual
// switch, so they are the host's view, not what the guest reports.
package vmstats

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"owohost/internal/rescue"
)

const (
	interval      = 2 * time.Second
	spaceInterval = time.Minute
	diskRetry     = 30 * time.Second // before the helper is asked again after it failed
	window        = 5 * time.Minute
)

// Reasons a series, or the disk or network part of one, can be empty. A disk part can also carry the
// privileged helper's own code.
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

// Reading is what a VM process has used so far. Instance changes when the VM is stopped and started
// again, so the next sample starts a new baseline.
type Reading struct {
	Seconds  float64 // processor time
	Instance string
	PID      int
	Memory   uint64 // bytes of host memory held now
	Disk     *Bytes // nil when only the privileged helper may read it
}

// Bytes are what a process read from and wrote to disks.
type Bytes struct {
	Read  uint64 `json:"read"`
	Write uint64 `json:"write"`
}

// Packets are what a virtual network adapter received and sent.
type Packets struct{ Received, Sent uint64 }

// Source finds the process that runs the VM with this configuration file and reads it.
type Source interface {
	Read(path string) (Reading, error)
}

// Options are readings not every system has. DiskIO returns the counters of every VM process, or a
// reason; Packets those of every connected adapter by MAC address. Either may be nil.
type Options struct {
	DiskIO  func(context.Context) (map[int]Bytes, string)
	Packets func() map[string]Packets
}

// Machine is what the sampler needs to know about one VM.
type Machine struct {
	ID, Path  string
	VCPUs     int
	MemoryMiB int
	Running   bool
}

// Point is one sample. A nil rate was not measured.
type Point struct {
	At        time.Time `json:"at"`
	CPU       float64   `json:"cpu"`       // percent of the VM's vCPUs
	Memory    uint64    `json:"memory"`    // bytes
	DiskRead  *float64  `json:"diskRead"`  // bytes per second
	DiskWrite *float64  `json:"diskWrite"` // bytes per second
	Received  *float64  `json:"received"`  // packets per second
	Sent      *float64  `json:"sent"`      // packets per second
}

// Series is the last five minutes of one VM.
type Series struct {
	Available   bool    `json:"available"`
	Reason      string  `json:"reason,omitempty"`
	DiskReason  string  `json:"diskReason,omitempty"`
	NetReason   string  `json:"netReason,omitempty"`
	VCPUs       int     `json:"vcpus"`
	MemoryLimit uint64  `json:"memoryLimit"` // bytes the VM is configured with
	Points      []Point `json:"points"`
	Space       *Space  `json:"space"` // nil until it has been measured
}

// Now is the newest sample of one VM, for the list of all of them.
type Now struct {
	ID          string `json:"id"`
	MemoryLimit uint64 `json:"memoryLimit"`
	Point       *Point `json:"point"` // nil while stopped or still being sampled
	Space       *Space `json:"space"`
}

type track struct {
	prev     Reading
	prevAt   time.Time
	hasPrev  bool
	packets  *Packets
	points   []Point
	reason   string
	disk     string
	net      string
	reported string
}

type Sampler struct {
	source   Source
	opts     Options
	machines func() []Machine

	diskReason  string // why the helper gave no counters, and when to ask again
	diskRetryAt time.Time

	mu     sync.RWMutex
	tracks map[string]*track
	spaces map[string]Space
}

func New(source Source, machines func() []Machine, opts Options) *Sampler {
	return &Sampler{source: source, opts: opts, machines: machines, tracks: map[string]*track{}, spaces: map[string]Space{}}
}

// Sample reads every running VM once. Stopped or removed VMs lose their history.
func (s *Sampler) Sample(ctx context.Context, now time.Time) {
	list := s.machines()
	type result struct {
		reading Reading
		err     error
		packets *Packets
	}
	results := map[string]result{}
	needDisk := false
	var adapters map[string]Packets
	for _, m := range list {
		if !m.Running {
			continue
		}
		r, err := s.source.Read(m.Path)
		if err == nil && r.Disk == nil {
			needDisk = true
		}
		res := result{reading: r, err: err}
		if err == nil && s.opts.Packets != nil {
			if adapters == nil {
				adapters = s.opts.Packets()
			}
			res.packets = sumPackets(adapters, adapterAddresses(m.Path))
		}
		results[m.ID] = res
	}
	var disks map[int]Bytes
	if needDisk {
		disks = s.diskCounters(ctx, now)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range list {
		res, ok := results[m.ID]
		if !ok {
			continue
		}
		t := s.tracks[m.ID]
		if t == nil {
			t = &track{}
			s.tracks[m.ID] = t
		}
		t.disk, t.net = "", ""
		if res.reading.Disk == nil {
			if b, ok := disks[res.reading.PID]; ok {
				res.reading.Disk = &b
			} else if t.disk = s.diskReason; t.disk == "" {
				t.disk = ReasonUnavailable
			}
		}
		if s.opts.Packets == nil {
			t.net = ReasonUnsupported
		} else if res.packets == nil {
			t.net = ReasonUnavailable
		}
		t.add(m, res.reading, res.err, res.packets, now)
	}
	for id := range s.tracks {
		if _, live := results[id]; !live {
			delete(s.tracks, id)
		}
	}
}

// diskCounters asks the helper, but leaves it alone for a while after a failure.
func (s *Sampler) diskCounters(ctx context.Context, now time.Time) map[int]Bytes {
	if s.opts.DiskIO == nil {
		s.diskReason = ReasonUnsupported
		return nil
	}
	if now.Before(s.diskRetryAt) {
		return nil
	}
	counters, reason := s.opts.DiskIO(ctx)
	s.diskReason = reason
	if reason != "" {
		s.diskRetryAt = now.Add(diskRetry)
	}
	return counters
}

func sumPackets(adapters map[string]Packets, addresses []string) *Packets {
	var sum *Packets
	for _, mac := range addresses {
		if p, ok := adapters[mac]; ok {
			if sum == nil {
				sum = &Packets{}
			}
			sum.Received += p.Received
			sum.Sent += p.Sent
		}
	}
	return sum
}

func (t *track) add(m Machine, r Reading, err error, packets *Packets, now time.Time) {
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
			slog.Warn("vm process", "vm", m.ID, "error", err)
		}
	}
	if t.reason != "" {
		t.hasPrev, t.points = false, nil
		return
	}
	if elapsed := now.Sub(t.prevAt).Seconds(); t.hasPrev && r.Instance == t.prev.Instance && r.Seconds >= t.prev.Seconds && elapsed > 0 {
		p := Point{At: now.UTC(), Memory: r.Memory}
		p.CPU = min(100, max(0, (r.Seconds-t.prev.Seconds)/(elapsed*float64(m.VCPUs))*100))
		if a, b := t.prev.Disk, r.Disk; a != nil && b != nil {
			p.DiskRead, p.DiskWrite = rate(a.Read, b.Read, elapsed), rate(a.Write, b.Write, elapsed)
		}
		if a, b := t.packets, packets; a != nil && b != nil {
			p.Received, p.Sent = rate(a.Received, b.Received, elapsed), rate(a.Sent, b.Sent, elapsed)
		}
		t.points = append(t.points, p)
	}
	t.prev, t.prevAt, t.hasPrev, t.packets = r, now, true, packets
	cut := 0
	for cut < len(t.points) && now.Sub(t.points[cut].At) >= window {
		cut++
	}
	t.points = t.points[cut:]
}

// rate is nil when the counter went down: it started again, or ran over its 32 bits.
func rate(before, now uint64, seconds float64) *float64 {
	if now < before {
		return nil
	}
	v := float64(now-before) / seconds
	return &v
}

func (s *Sampler) space(id string) *Space {
	if space, ok := s.spaces[id]; ok {
		return &space
	}
	return nil
}

// Series returns false when the VM is not in the inventory.
func (s *Sampler) Series(id string) (Series, bool) {
	for _, m := range s.machines() {
		if m.ID != id {
			continue
		}
		s.mu.RLock()
		defer s.mu.RUnlock()
		out := Series{VCPUs: m.VCPUs, MemoryLimit: memoryLimit(m), Points: []Point{}, Space: s.space(id)}
		t := s.tracks[id]
		switch {
		case !m.Running:
			out.Reason = ReasonNotRunning
		case t == nil:
			out.Available = true // first sample is still being taken
		case t.reason != "":
			out.Reason = t.reason
		default:
			out.Available, out.DiskReason, out.NetReason = true, t.disk, t.net
			out.Points = append(out.Points, t.points...)
		}
		return out, true
	}
	return Series{}, false
}

// Latest returns the newest sample of every VM in the inventory.
func (s *Sampler) Latest() []Now {
	list := s.machines()
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Now, 0, len(list))
	for _, m := range list {
		n := Now{ID: m.ID, MemoryLimit: memoryLimit(m), Space: s.space(m.ID)}
		if t := s.tracks[m.ID]; m.Running && t != nil && len(t.points) > 0 {
			p := t.points[len(t.points)-1]
			n.Point = &p
		}
		out = append(out, n)
	}
	return out
}

func memoryLimit(m Machine) uint64 { return uint64(max(0, m.MemoryMiB)) << 20 }

// PIDs names the VM each process runs, by the newest samples.
func (s *Sampler) PIDs() map[int]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[int]string{}
	for id, t := range s.tracks {
		if t.hasPrev {
			out[t.prev.PID] = id
		}
	}
	return out
}

// Measure adds up the files of every VM. It reads folders, so it runs far less often than Sample.
func (s *Sampler) Measure() {
	spaces := map[string]Space{}
	for _, m := range s.machines() {
		if space, err := MeasureSpace(m.Path); err == nil {
			spaces[m.ID] = space
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spaces = spaces
}

func (s *Sampler) Run(ctx context.Context) {
	go func() {
		for ctx.Err() == nil {
			pause := spaceInterval
			if rescue.Do("machine sizes", s.Measure); len(s.machines()) == 0 {
				pause = interval // the inventory has not been read yet
			}
			select {
			case <-ctx.Done():
			case <-time.After(pause):
			}
		}
	}()
	for ctx.Err() == nil {
		rescue.Do("machine monitor", func() { s.Sample(ctx, time.Now()) })
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
