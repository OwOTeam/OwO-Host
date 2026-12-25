// Package schedule runs power tasks at set times: virtual machine power actions, and Wake-on-LAN
// for other machines on the network.
package schedule

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"
)

// Task is one scheduled action. Days are weekdays, Sunday 0; At is "HH:MM" in the host's time zone.
type Task struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`             // "vm" or "wol"
	VMID    string `json:"vmId,omitempty"`   // kind vm
	VMName  string `json:"vmName,omitempty"` // shown, and the confirmation a protected machine needs
	Action  string `json:"action,omitempty"` // kind vm: on, shutdown, suspend, restart
	MAC     string `json:"mac,omitempty"`    // kind wol
	At      string `json:"at"`
	Days    []int  `json:"days"`
	Enabled bool   `json:"enabled"`
	// LastRun and LastResult say how the latest run went ("ok" or an error code).
	LastRun    *time.Time `json:"lastRun,omitempty"`
	LastResult string     `json:"lastResult,omitempty"`
	// Started is the minute the task last began for. It is saved before the task runs, so neither a
	// restart of the panel nor a repeated hour runs it twice.
	Started *time.Time `json:"started,omitempty"`
}

// catchUp is how far back a tick looks for minutes the last one did not see. After a longer sleep of
// the host or a jump of its clock, what was missed stays missed.
const catchUp = 5 * time.Minute

var (
	ErrInvalid  = errors.New("invalid task")
	ErrNotFound = errors.New("no such task")

	clock   = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	actions = []string{"on", "shutdown", "suspend", "restart"}
)

func (t Task) valid() bool {
	if t.Name == "" || len(t.Name) > 64 || !clock.MatchString(t.At) || len(t.Days) == 0 || len(t.Days) > 7 {
		return false
	}
	for _, d := range t.Days {
		if d < 0 || d > 6 {
			return false
		}
	}
	switch t.Kind {
	case "vm":
		return t.VMID != "" && slices.Contains(actions, t.Action)
	case "wol":
		_, err := ParseMAC(t.MAC)
		return err == nil
	}
	return false
}

// due says whether the task should start in this minute. A time that a clock change skips is due in the
// first minute after the gap; one that comes twice, only the first time.
func (t Task) due(minute time.Time) bool {
	const day, wall = "2006-01-02", "15:04"
	if !t.Enabled || !slices.Contains(t.Days, int(minute.Weekday())) || t.At > minute.Format(wall) {
		return false
	}
	before := minute.Add(-time.Minute)
	if before.Format(day) == minute.Format(day) && t.At <= before.Format(wall) {
		return false
	}
	last := t.Started
	if last == nil {
		last = t.LastRun // saved by an older version
	}
	if last == nil {
		return true
	}
	at := last.In(minute.Location())
	return at.Format(day) != minute.Format(day) || at.Format(wall) < t.At
}

// Next is when the task starts next after now, in now's time zone; nil while it is paused.
func (t Task) Next(now time.Time) *time.Time {
	at, err := time.Parse("15:04", t.At)
	if !t.Enabled || err != nil {
		return nil
	}
	for day := range 8 { // today's time may have passed, so the same weekday again
		next := time.Date(now.Year(), now.Month(), now.Day()+day, at.Hour(), at.Minute(), 0, 0, now.Location())
		if next.After(now) && slices.Contains(t.Days, int(next.Weekday())) {
			return &next
		}
	}
	return nil
}

// Runner carries out a task and answers "" or an error code.
type Runner func(ctx context.Context, t Task) string

type Store struct {
	file string
	run  Runner
	Now  func() time.Time
	mu   sync.Mutex
	list []Task
	last time.Time                // the latest minute looked at
	tail map[string]chan struct{} // per machine, closed when its latest task has ended
	runs sync.WaitGroup
}

func Open(dir string, run Runner) (*Store, error) {
	s := &Store{file: filepath.Join(dir, "schedules.json"), run: run, Now: time.Now, list: []Task{}, tail: map[string]chan struct{}{}}
	data, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &s.list)
	}
	return s, err
}

func (s *Store) List() []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.list)
}

// Put adds a task (empty ID) or replaces one, keeping its run history.
func (s *Store) Put(t Task) (Task, error) {
	if t.Kind == "wol" {
		mac, err := ParseMAC(t.MAC)
		if err == nil {
			t.MAC = mac.String()
		}
		t.VMID, t.VMName, t.Action = "", "", ""
	} else {
		t.MAC = ""
	}
	slices.Sort(t.Days)
	t.Days = slices.Compact(t.Days)
	if !t.valid() {
		return Task{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.Clone(s.list)
	if t.ID == "" {
		b := make([]byte, 6)
		rand.Read(b)
		t.ID, t.LastRun, t.LastResult, t.Started = hex.EncodeToString(b), nil, "", nil
		next = append(next, t)
	} else {
		i := slices.IndexFunc(s.list, func(o Task) bool { return o.ID == t.ID })
		if i < 0 {
			return Task{}, ErrNotFound
		}
		t.LastRun, t.LastResult, t.Started = next[i].LastRun, next[i].LastResult, next[i].Started
		next[i] = t
	}
	return t, s.save(next)
}

func (s *Store) Delete(id string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.list, func(o Task) bool { return o.ID == id })
	if i < 0 {
		return Task{}, ErrNotFound
	}
	t := s.list[i]
	return t, s.save(slices.Delete(slices.Clone(s.list), i, i+1))
}

// save makes next the list once it is on disk, so what the page shows is what a restart keeps.
func (s *Store) save(next []Task) error {
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	temp := s.file + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temp, s.file); err != nil {
		return err
	}
	s.list = next
	return nil
}

// Tick starts every task that became due since the last tick, without waiting for any of them. Tasks of
// one machine follow each other in order; a slow one does not hold up other machines.
func (s *Store) Tick(ctx context.Context) {
	// Without the monotonic reading, which stands still while the host sleeps.
	now := s.Now().Round(0)
	current := now.Truncate(time.Minute)
	s.mu.Lock()
	defer s.mu.Unlock()
	first := current
	if gap := current.Sub(s.last); gap > 0 && gap <= catchUp {
		first = s.last.Add(time.Minute)
	}
	s.last = current
	var due []Task
	next := slices.Clone(s.list)
	for minute := first; !minute.After(current); minute = minute.Add(time.Minute) {
		for i := range next {
			if next[i].due(minute) {
				started := minute
				next[i].Started = &started
				due = append(due, next[i])
			}
		}
	}
	if len(due) == 0 {
		return
	}
	if err := s.save(next); err != nil {
		slog.Error("schedule save", "error", err)
		s.list = next // still not twice while the panel runs
	}
	for _, t := range due {
		s.start(ctx, t, now)
	}
}

// start runs t on its own, after the tasks of the same machine that came before. s.mu is held.
func (s *Store) start(ctx context.Context, t Task, now time.Time) {
	before, ended := s.tail[t.VMID], make(chan struct{})
	if t.VMID != "" {
		s.tail[t.VMID] = ended
	}
	s.runs.Add(1)
	go func() {
		defer s.runs.Done()
		defer close(ended)
		if before != nil {
			<-before
		}
		result := s.run(ctx, t)
		if result == "" {
			result = "ok"
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if i := slices.IndexFunc(s.list, func(o Task) bool { return o.ID == t.ID }); i >= 0 {
			s.list[i].LastRun, s.list[i].LastResult = &now, result
			if err := s.save(s.list); err != nil {
				slog.Error("schedule save", "error", err)
			}
		}
	}()
}

// Run ticks every 20 seconds, so each minute is seen at least twice.
func (s *Store) Run(ctx context.Context) {
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Second):
		}
	}
}
