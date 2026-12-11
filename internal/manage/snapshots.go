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

// ValidSnapshotName keeps names usable as a vmrun argument and unambiguous in its output.
func ValidSnapshotName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 60 || strings.TrimSpace(name) != name || strings.HasPrefix(name, "-") {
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
	return s.driver.Snapshots(ctx, m.Path)
}

// Take works while the machine runs or is off; a suspended or paused one cannot be captured.
func (s *Service) Take(ctx context.Context, id, name string) string {
	if !ValidSnapshotName(name) {
		return "invalidName"
	}
	return s.run(ctx, id, name, "", rule{stable: true, absent: true}, s.driver.TakeSnapshot)
}

// Revert discards everything since the snapshot, so protected machines need their name typed.
func (s *Service) Revert(ctx context.Context, id, name, confirm string) string {
	return s.run(ctx, id, name, confirm, rule{stable: true}, s.driver.RevertSnapshot)
}

func (s *Service) DeleteSnapshot(ctx context.Context, id, name, confirm string) string {
	return s.run(ctx, id, name, confirm, rule{}, s.driver.DeleteSnapshot)
}

// rule says what a snapshot operation needs: a running or stopped machine, and a name that is new (absent) or exists.
type rule struct{ stable, absent bool }

func (s *Service) run(ctx context.Context, id, name, confirm string, r rule, do func(ctx context.Context, vmxPath, name string) string) string {
	m, ok := s.find(id)
	if !ok {
		return "notFound"
	}
	if !r.absent && s.guard.Protected(m.Name) && confirm != m.Name {
		return "confirmRequired"
	}
	release, ok := s.guard.Hold(id)
	if !ok {
		return "busy"
	}
	defer release()
	if r.stable {
		if state, code := s.driver.PowerState(ctx, id); code != "" {
			return code
		} else if state != "poweredOn" && state != "poweredOff" {
			return "stateConflict"
		}
	}
	list, code := s.driver.Snapshots(ctx, m.Path)
	if code != "" {
		return code
	}
	found := slices.ContainsFunc(list, func(e Snapshot) bool { return e.Name == name })
	switch {
	case r.absent && found:
		return "exists"
	case !r.absent && !found:
		return "notFound"
	}
	return do(ctx, m.Path, name)
}
