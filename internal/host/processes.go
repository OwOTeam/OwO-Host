package host

import (
	"cmp"
	"context"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

// Process is one running program. There is no command line: it can hold passwords.
type Process struct {
	PID     int32     `json:"pid"`
	Name    string    `json:"name"`
	User    string    `json:"user"`
	CPU     float64   `json:"cpu"`    // percent of the whole host
	Memory  uint64    `json:"memory"` // bytes in use
	Started time.Time `json:"started"`
}

// ProcessList is the busiest processes: the top ones by processor time and by memory.
type ProcessList struct {
	At        time.Time `json:"at"`
	Total     int       `json:"total"`
	Processes []Process `json:"processes"`
}

const (
	topProcesses = 50
	// A list younger than this is handed out again; an older baseline is too stale to compare with.
	processesFresh = 2 * time.Second
	processesStale = 15 * time.Second
	firstInterval  = time.Second
)

type usage struct {
	pid     int32
	created int64 // milliseconds; tells a reused number from the old process
	cpu     float64
	memory  uint64
	handle  *process.Process
}

// ProcessSampler compares two looks at the process table. It only works while somebody asks.
type ProcessSampler struct {
	mu       sync.Mutex
	at       time.Time
	previous map[int32]usage
	last     ProcessList
}

// Top returns the busiest processes. The first call takes a second, to have something to compare.
func (s *ProcessSampler) Top(ctx context.Context) (ProcessList, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last.At.After(time.Now().Add(-processesFresh)) {
		return s.last, nil
	}
	if time.Since(s.at) > processesStale {
		now, err := readProcesses(ctx)
		if err != nil {
			return ProcessList{}, err
		}
		s.at, s.previous = time.Now(), now
		select {
		case <-ctx.Done():
			return ProcessList{}, ctx.Err()
		case <-time.After(firstInterval):
		}
	}
	now, err := readProcesses(ctx)
	if err != nil {
		return ProcessList{}, err
	}
	at := time.Now()
	list := busiest(s.previous, now, at.Sub(s.at).Seconds(), runtime.NumCPU())
	for i := range list {
		u := now[list[i].PID]
		list[i].Name, _ = u.handle.NameWithContext(ctx)
		list[i].User, _ = u.handle.UsernameWithContext(ctx)
	}
	s.at, s.previous = at, now
	s.last = ProcessList{At: at.UTC(), Total: len(now), Processes: list}
	return s.last, nil
}

func readProcesses(ctx context.Context) (map[int32]usage, error) {
	all, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int32]usage, len(all))
	for _, p := range all {
		// One that ends while it is read is left out.
		times, err := p.TimesWithContext(ctx)
		if err != nil {
			continue
		}
		u := usage{pid: p.Pid, cpu: times.User + times.System, handle: p}
		u.created, _ = p.CreateTimeWithContext(ctx)
		if m, err := p.MemoryInfoWithContext(ctx); err == nil && m != nil {
			u.memory = m.RSS
		}
		out[p.Pid] = u
	}
	return out, nil
}

// busiest compares two looks and keeps the top processes by each measure, busiest first.
func busiest(before, now map[int32]usage, seconds float64, cores int) []Process {
	all := make([]Process, 0, len(now))
	for pid, u := range now {
		p := Process{PID: pid, Memory: u.memory, Started: time.UnixMilli(u.created).UTC()}
		if old, ok := before[pid]; ok && old.created == u.created && seconds > 0 && u.cpu >= old.cpu {
			p.CPU = min(100, (u.cpu-old.cpu)/seconds/float64(cores)*100)
		}
		all = append(all, p)
	}
	byCPU := func(a, b Process) int {
		return cmp.Or(cmp.Compare(b.CPU, a.CPU), cmp.Compare(b.Memory, a.Memory), cmp.Compare(a.PID, b.PID))
	}
	slices.SortFunc(all, func(a, b Process) int { return cmp.Or(cmp.Compare(b.Memory, a.Memory), cmp.Compare(a.PID, b.PID)) })
	keep := map[int32]bool{}
	for _, p := range all[:min(len(all), topProcesses)] {
		keep[p.PID] = true
	}
	slices.SortFunc(all, byCPU)
	for _, p := range all[:min(len(all), topProcesses)] {
		keep[p.PID] = true
	}
	return slices.DeleteFunc(all, func(p Process) bool { return !keep[p.PID] })
}
