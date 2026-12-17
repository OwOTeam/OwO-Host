// Package schedule runs power tasks at set times: virtual machine power actions, and Wake-on-LAN
// for other machines on the network.
package schedule

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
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
}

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

// due says whether the task should run in the minute of now.
func (t Task) due(now time.Time) bool {
	if !t.Enabled || now.Format("15:04") != t.At || !slices.Contains(t.Days, int(now.Weekday())) {
		return false
	}
	return t.LastRun == nil || !t.LastRun.Truncate(time.Minute).Equal(now.Truncate(time.Minute))
}

// Runner carries out a task and answers "" or an error code.
type Runner func(ctx context.Context, t Task) string

type Store struct {
	file string
	run  Runner
	Now  func() time.Time
	mu   sync.Mutex
	list []Task
}

func Open(dir string, run Runner) (*Store, error) {
	s := &Store{file: filepath.Join(dir, "schedules.json"), run: run, Now: time.Now, list: []Task{}}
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
	if t.ID == "" {
		b := make([]byte, 6)
		rand.Read(b)
		t.ID, t.LastRun, t.LastResult = hex.EncodeToString(b), nil, ""
		s.list = append(s.list, t)
	} else {
		i := slices.IndexFunc(s.list, func(o Task) bool { return o.ID == t.ID })
		if i < 0 {
			return Task{}, ErrNotFound
		}
		t.LastRun, t.LastResult = s.list[i].LastRun, s.list[i].LastResult
		s.list[i] = t
	}
	return t, s.save()
}

func (s *Store) Delete(id string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.list, func(o Task) bool { return o.ID == id })
	if i < 0 {
		return Task{}, ErrNotFound
	}
	t := s.list[i]
	s.list = slices.Delete(s.list, i, i+1)
	return t, s.save()
}

func (s *Store) save() error {
	data, err := json.MarshalIndent(s.list, "", "  ")
	if err != nil {
		return err
	}
	temp := s.file + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, s.file)
}

// Tick runs every task due now, one after another, and records how each went.
func (s *Store) Tick(ctx context.Context) {
	now := s.Now()
	s.mu.Lock()
	var due []Task
	for _, t := range s.list {
		if t.due(now) {
			due = append(due, t)
		}
	}
	s.mu.Unlock()
	for _, t := range due {
		result := s.run(ctx, t)
		if result == "" {
			result = "ok"
		}
		s.mu.Lock()
		if i := slices.IndexFunc(s.list, func(o Task) bool { return o.ID == t.ID }); i >= 0 {
			s.list[i].LastRun, s.list[i].LastResult = &now, result
			s.save()
		}
		s.mu.Unlock()
	}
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
