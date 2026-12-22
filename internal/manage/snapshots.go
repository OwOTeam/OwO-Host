package manage

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Snapshot is one entry of a machine's snapshot tree. Depth 0 is a root.
type Snapshot struct {
	Name  string
	Depth int
}

// vmrunFinds is false for a name that vmrun reads as a path through the snapshot tree: with "a/b" it
// would look for b below a, and could act on that snapshot instead.
func vmrunFinds(name string) bool { return !strings.ContainsAny(name, `/\`) }

// ValidSnapshotName keeps names usable as a vmrun argument and unambiguous in its output.
func ValidSnapshotName(name string) bool {
	if name == "" || !vmrunFinds(name) || utf8.RuneCountInString(name) > 60 || strings.TrimSpace(name) != name || strings.HasPrefix(name, "-") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func (s *Service) Snapshots(ctx context.Context, id string) ([]Snapshot, string) {
	m, ok := s.find(id)
	if !ok {
		return nil, "notFound"
	}
	// vmrun drops a snapshot from its list long before the disks are merged, so keep showing it until then.
	if task, _ := s.Task(id); task.Running && task.Action == "deleteSnapshot" {
		return task.before, ""
	}
	return s.driver.Snapshots(ctx, m.Path)
}

// Task is a machine's latest operation of one kind: a snapshot, a clone or work on its disks. They run
// in the background, because writing the memory of a running machine or rewriting a disk can take far
// longer than a browser waits for an answer.
type Task struct {
	Action, Name, Code string // Action: snapshot, revert, deleteSnapshot, clone, defragment, shrink or growDisk; Code is "" on success
	Running            bool
	before             []Snapshot // the tree when the operation started
}

// Task returns the latest snapshot operation since the panel started.
func (s *Service) Task(id string) (Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	return t, ok
}

// Take, Revert and DeleteSnapshot check the request and return why it is refused. On "" the operation
// has started, holds the machine until it ends, and then passes its outcome to done.

// Take works while the machine runs or is off; a suspended or paused one cannot be captured.
func (s *Service) Take(ctx context.Context, id, name string, done func(code string)) string {
	if !ValidSnapshotName(name) {
		return "invalidName"
	}
	return s.start(ctx, id, name, "", rule{action: "snapshot", stable: true, absent: true}, s.driver.TakeSnapshot, done)
}

// Revert discards everything since the snapshot, so protected machines need their name typed.
func (s *Service) Revert(ctx context.Context, id, name, confirm string, done func(code string)) string {
	return s.start(ctx, id, name, confirm, rule{action: "revert", stable: true}, s.driver.RevertSnapshot, done)
}

// DeleteSnapshot refuses a snapshot that linked clones still need (hasClones; CloneNames says which).
func (s *Service) DeleteSnapshot(ctx context.Context, id, name, confirm string, done func(code string)) string {
	return s.start(ctx, id, name, confirm, rule{action: "deleteSnapshot"}, s.driver.DeleteSnapshot, done)
}

// rule says what an operation needs: a running or stopped machine, and a name that is new (absent) or exists.
type rule struct {
	action         string
	stable, absent bool
}

func (s *Service) start(ctx context.Context, id, name, confirm string, r rule, do func(ctx context.Context, vmxPath, name string) string, done func(string)) string {
	if !vmrunFinds(name) {
		return "snapshotPath"
	}
	m, ok := s.find(id)
	if !ok {
		return "notFound"
	}
	if !r.absent && s.guard.ProtectedMachine(m) && confirm != m.Name {
		return "confirmRequired"
	}
	release, ok := s.guard.Hold(id)
	if !ok {
		return "busy"
	}
	list, code := s.ready(ctx, m.ID, m.Path, name, r)
	if code != "" {
		release()
		return code
	}
	if r.action == "deleteSnapshot" && len(s.clonesOf(m, name)) > 0 {
		release()
		return "hasClones"
	}
	s.background(s.tasks, id, Task{Action: r.action, Name: name, before: list}, release, done, func() string {
		return do(context.WithoutCancel(ctx), m.Path, name)
	})
	return ""
}

// background runs work on machine id, which the caller holds until release. book keeps how it goes,
// and done gets the outcome before the machine is free again. Work goes on when the panel stops, as
// far as the system lets VMware's tools live on, but a new panel knows nothing of it.
func (s *Service) background(book map[string]Task, id string, task Task, release func(), done func(code string), work func() string) {
	task.Running = true
	s.mu.Lock()
	book[id] = task
	s.mu.Unlock()
	go func() {
		task.Code = work()
		task.Running = false
		done(task.Code)
		s.mu.Lock()
		book[id] = task
		s.mu.Unlock()
		release()
	}()
}

// ready checks the request and returns the tree it was checked against.
func (s *Service) ready(ctx context.Context, id, vmxPath, name string, r rule) ([]Snapshot, string) {
	if r.stable {
		if state, code := s.driver.PowerState(ctx, id); code != "" {
			return nil, code
		} else if state != "poweredOn" && state != "poweredOff" {
			return nil, "stateConflict"
		}
	}
	list, code := s.driver.Snapshots(ctx, vmxPath)
	if code != "" {
		return nil, code
	}
	found := slices.ContainsFunc(list, func(e Snapshot) bool { return e.Name == name })
	switch {
	case r.absent && found:
		return nil, "exists"
	case !r.absent && !found:
		return nil, "notFound"
	}
	return list, ""
}
