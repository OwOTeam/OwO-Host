package manage

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"owovm/internal/inventory"
)

// CloneSpec describes a copy. A linked clone shares the source's disks up to Snapshot, so it needs
// one; a full clone copies everything and may start from a snapshot too.
type CloneSpec struct {
	Name     string
	Linked   bool
	Snapshot string
}

// CloneTask returns the latest clone started from machine id since the panel started.
func (s *Service) CloneTask(id string) (Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.clones[id]
	return t, ok
}

// taken reports whether another machine already shows or files under name.
func (s *Service) taken(name string) bool {
	return slices.ContainsFunc(s.machines.Snapshot().Machines, func(m inventory.Machine) bool {
		return strings.EqualFold(m.Name, name) || strings.EqualFold(m.File, name)
	})
}

// Clone copies a stopped machine into the virtual machine folder and registers the copy. Copying
// disks takes long, so it runs in the background like snapshots; done gets the outcome.
func (s *Service) Clone(ctx context.Context, id string, spec CloneSpec, done func(code string)) string {
	if s.vmDir == "" {
		return "noVMDir"
	}
	if !ValidName(spec.Name) || (spec.Snapshot != "" && !ValidSnapshotName(spec.Snapshot)) || (spec.Linked && spec.Snapshot == "") {
		return "invalidSpec"
	}
	if s.taken(spec.Name) || s.guard.Protected(spec.Name) {
		return "exists"
	}
	m, ok := s.find(id)
	if !ok {
		return "notFound"
	}
	dir := filepath.Join(s.vmDir, spec.Name)
	if _, err := os.Lstat(dir); err == nil {
		return "exists"
	}
	release, ok := s.guard.Hold(id)
	if !ok {
		return "busy"
	}
	if state, code := s.driver.PowerState(ctx, id); code != "" || state != "poweredOff" {
		release()
		if code != "" {
			return code
		}
		return "stateConflict"
	}
	if spec.Snapshot != "" {
		list, code := s.driver.Snapshots(ctx, m.Path)
		if code != "" {
			release()
			return code
		}
		if !slices.ContainsFunc(list, func(e Snapshot) bool { return e.Name == spec.Snapshot }) {
			release()
			return "notFound"
		}
	}
	task := Task{Action: "clone", Name: spec.Name, Running: true}
	s.mu.Lock()
	s.clones[id] = task
	s.mu.Unlock()
	go func() {
		work := context.WithoutCancel(ctx)
		target := filepath.Join(dir, spec.Name+".vmx")
		task.Code = s.driver.Clone(work, m.Path, target, spec.Linked, spec.Snapshot, spec.Name)
		if task.Code == "" {
			task.Code = freshAddresses(target)
		}
		if task.Code == "" {
			_, task.Code = s.driver.Register(work, spec.Name, target)
		}
		if task.Code != "" {
			// The folder did not exist before, so all of it is the failed copy.
			os.RemoveAll(dir)
		}
		s.machines.Refresh(work)
		task.Running = false
		done(task.Code)
		s.mu.Lock()
		s.clones[id] = task
		s.mu.Unlock()
		release()
	}()
	return ""
}

// RegisterExisting adds a .vmx inside the virtual machine folder to Workstation's library, for
// example one copied in from another host.
func (s *Service) RegisterExisting(ctx context.Context, path string) (string, string) {
	if s.vmDir == "" {
		return "", "noVMDir"
	}
	clean := filepath.Clean(path)
	rel, err := filepath.Rel(s.vmDir, clean)
	if !filepath.IsAbs(path) || err != nil || rel == "." || strings.HasPrefix(rel, "..") || !strings.EqualFold(filepath.Ext(clean), ".vmx") {
		return "", "outsideVMDir"
	}
	if info, err := os.Stat(clean); err != nil || !info.Mode().IsRegular() {
		return "", "notFound"
	}
	if slices.ContainsFunc(s.machines.Snapshot().Machines, func(m inventory.Machine) bool { return samePath(m.Path, clean) }) {
		return "", "exists"
	}
	name := strings.TrimSuffix(filepath.Base(clean), filepath.Ext(clean))
	id, code := s.driver.Register(ctx, name, clean)
	if code == "" {
		s.machines.Refresh(ctx)
	}
	return id, code
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if filepath.Separator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// Unregister removes a stopped machine from Workstation's library and keeps its files. Protected
// machines cannot be removed from here; the name must be typed.
func (s *Service) Unregister(ctx context.Context, id, confirm string) string {
	m, ok := s.find(id)
	if !ok {
		return "notFound"
	}
	if s.guard.ProtectedMachine(m) {
		return "protected"
	}
	if confirm != m.Name {
		return "confirmRequired"
	}
	release, ok := s.guard.Hold(id)
	if !ok {
		return "busy"
	}
	defer release()
	if state, code := s.driver.PowerState(ctx, id); code != "" {
		return code
	} else if state != "poweredOff" {
		return "stateConflict"
	}
	if code := s.driver.Unregister(ctx, m.Path); code != "" {
		slog.Warn("unregister", "vm", m.Name, "code", code)
		return code
	}
	s.machines.Refresh(ctx)
	return ""
}

// maintenance says what each upkeep task needs: the power state, and whether it changes the
// machine for good, which asks a protected machine's name.
var maintenance = map[string]struct {
	state     string
	permanent bool
}{
	"upgrade":      {"poweredOff", true},
	"installTools": {"poweredOn", false},
	"defragment":   {"poweredOff", false},
	"shrink":       {"poweredOff", true},
}

// Maintain runs one upkeep task: upgrade the virtual hardware (the .vmx is kept as .owovm.bak first),
// mount the VMware Tools installer, or defragment or shrink every disk.
func (s *Service) Maintain(ctx context.Context, id, action, confirm string) string {
	rule, known := maintenance[action]
	if !known {
		return "invalidSpec"
	}
	m, ok := s.find(id)
	if !ok {
		return "notFound"
	}
	if rule.permanent && s.guard.ProtectedMachine(m) && confirm != m.Name {
		return "confirmRequired"
	}
	release, ok := s.guard.Hold(id)
	if !ok {
		return "busy"
	}
	defer release()
	if state, code := s.driver.PowerState(ctx, id); code != "" {
		return code
	} else if state != rule.state {
		return "stateConflict"
	}
	switch action {
	case "upgrade":
		raw, err := os.ReadFile(m.Path)
		if err != nil || os.WriteFile(m.Path+".owovm.bak", raw, vmxMode) != nil {
			return "saveFailed"
		}
		return s.driver.Upgrade(ctx, m.Path)
	case "installTools":
		return s.driver.InstallTools(ctx, m.Path)
	}
	if action == "shrink" {
		list, code := s.driver.Snapshots(ctx, m.Path)
		if code != "" {
			return code
		}
		if len(list) > 0 {
			return "hasSnapshots"
		}
	}
	f, err := readVMX(m.Path)
	if err != nil {
		return "unavailable"
	}
	for _, d := range f.Hardware().Disks {
		tidy := s.driver.Defragment
		if action == "shrink" {
			tidy = s.driver.Shrink
		}
		if code := tidy(ctx, diskPath(m.Path, d.File)); code != "" {
			return code
		}
	}
	return ""
}

// freshAddresses lets VMware generate new MAC addresses for a copy. vmrun keeps fixed ones, and two
// machines with the same address on one network break each other's connection.
func freshAddresses(vmxPath string) string {
	f, err := readVMX(vmxPath)
	if err != nil {
		return "unavailable"
	}
	changed := false
	for _, n := range f.Hardware().NICs {
		if n.MAC != "" {
			if f.SetNICMAC(n.Slot, "") != nil {
				return "saveFailed"
			}
			changed = true
		}
	}
	if changed && writeVMX(vmxPath, f.String()) != nil {
		return "saveFailed"
	}
	return ""
}
