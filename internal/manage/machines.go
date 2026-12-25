package manage

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"owohost/internal/inventory"
)

// CloneSpec describes a copy. A linked clone shares the source's disks up to Snapshot, so it needs
// one; a full clone copies everything and may start from a snapshot too.
type CloneSpec struct {
	Name     string
	Location string // the disk for the copy, "" for the default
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
	if !vmrunFinds(spec.Snapshot) {
		return "snapshotPath"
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
	folder, code := s.places.Dir(spec.Location)
	if code != "" {
		return code
	}
	if f, err := readVMX(m.Path); err == nil && !f.Editable() {
		return "vmxEncoding" // the copy needs addresses of its own
	}
	free, ok := s.reserve(spec.Name)
	if !ok {
		return "exists"
	}
	dir := filepath.Join(folder, spec.Name)
	if _, err := os.Lstat(dir); err == nil {
		free()
		return "exists"
	}
	unhold, ok := s.guard.Hold(id)
	if !ok {
		free()
		return "busy"
	}
	release := func() { unhold(); free() }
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
	s.background(s.clones, id, Task{Action: "clone", Name: spec.Name}, release, done, func() string {
		work := context.WithoutCancel(ctx)
		target := filepath.Join(dir, spec.Name+".vmx")
		code := s.driver.Clone(work, m.Path, target, spec.Linked, spec.Snapshot, spec.Name)
		if code == "" {
			code = freshAddresses(target)
		}
		if code == "" {
			_, code = s.driver.Register(work, spec.Name, target)
		}
		if code != "" {
			// The folder did not exist before, and the name is reserved: all of it is the failed copy.
			os.RemoveAll(dir)
		}
		s.machines.Refresh(work)
		return code
	})
	return ""
}

// RegisterExisting adds a .vmx inside a virtual machine folder to Workstation's library, for
// example one copied in from another host. On Linux the file has to belong to the panel user.
func (s *Service) RegisterExisting(ctx context.Context, path string) (string, string) {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(clean), ".vmx") || !s.places.Contains(clean) {
		return "", "outsideVMDir"
	}
	if info, err := os.Stat(clean); err != nil || !info.Mode().IsRegular() {
		return "", "notFound"
	}
	if !trusted(clean) {
		return "", "notOwned"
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

// Windows paths differ in case between what was configured and what Workstation wrote.
var foldPaths = filepath.Separator == '\\'

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if foldPaths {
		return strings.EqualFold(a, b)
	}
	return a == b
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

// UpkeepTask returns the latest work on machine id's disks since the panel started: defragment,
// shrink or growDisk.
func (s *Service) UpkeepTask(id string) (Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.upkeep[id]
	return t, ok
}

// Maintain runs one upkeep task: upgrade the virtual hardware (the .vmx is kept as .owohost.bak first)
// or mount the VMware Tools installer, which end before it returns; or defragment or shrink every
// disk. Those can take hours, so they run in the background like snapshots: started is true, and
// done gets the outcome.
func (s *Service) Maintain(ctx context.Context, id, action, confirm string, done func(code string)) (started bool, code string) {
	rule, known := maintenance[action]
	if !known {
		return false, "invalidSpec"
	}
	m, ok := s.find(id)
	if !ok {
		return false, "notFound"
	}
	if rule.permanent && s.guard.ProtectedMachine(m) && confirm != m.Name {
		return false, "confirmRequired"
	}
	release, ok := s.guard.Hold(id)
	if !ok {
		return false, "busy"
	}
	defer func() {
		if !started {
			release()
		}
	}()
	if state, code := s.driver.PowerState(ctx, id); code != "" {
		return false, code
	} else if state != rule.state {
		return false, "stateConflict"
	}
	switch action {
	case "upgrade":
		raw, err := os.ReadFile(m.Path)
		if err != nil || os.WriteFile(m.Path+".owohost.bak", raw, vmxMode) != nil {
			return false, "saveFailed"
		}
		return false, s.driver.Upgrade(ctx, m.Path)
	case "installTools":
		return false, s.driver.InstallTools(ctx, m.Path)
	}
	tidy := s.driver.Defragment
	if action == "shrink" {
		tidy = s.driver.Shrink
		list, code := s.driver.Snapshots(ctx, m.Path)
		if code != "" {
			return false, code
		}
		if len(list) > 0 {
			return false, "hasSnapshots"
		}
	}
	f, err := readVMX(m.Path)
	if err != nil {
		return false, "unavailable"
	}
	s.background(s.upkeep, id, Task{Action: action}, release, done, func() string {
		for _, d := range f.Hardware().Disks {
			if code := tidy(context.WithoutCancel(ctx), diskPath(m.Path, d.File)); code != "" {
				return code
			}
		}
		return ""
	})
	return true, ""
}

// freshAddresses lets VMware generate new MAC addresses for a copy, turns its console off and
// detaches the answer disc of an unattended installation.
// vmrun keeps fixed addresses, and two machines with the same MAC address on one network, or the
// same console port, break each other.
func freshAddresses(vmxPath string) string {
	f, err := readVMX(vmxPath)
	if err != nil {
		return "unavailable"
	}
	if !f.Editable() {
		return "vmxEncoding"
	}
	changed := removeAnswerDisc(f)
	if on, _, _ := f.Console(); on {
		if f.SetOption("console", "off") != nil {
			return "saveFailed"
		}
		changed = true
	}
	for _, n := range f.Hardware().NICs {
		if n.MAC != "" {
			if f.SetNICMAC(n.Slot, "") != nil {
				return "saveFailed"
			}
			changed = true
		}
	}
	if !changed {
		return ""
	}
	return writeCode(writeVMX(vmxPath, f))
}
