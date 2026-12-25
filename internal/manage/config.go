package manage

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"owohost/internal/vmx"
)

var ErrInUse = errors.New("image is mounted by a machine")

type DiskView struct {
	Slot, File string
	Bytes      int64 // 0 when the size cannot be read
}

// Config is the hardware read from the machine's .vmx.
type Config struct {
	CPU, MemoryMiB int
	Firmware       string
	Disks          []DiskView
	CDs            []vmx.CD
	NICs           []vmx.NIC
	Options        map[string]string // vmx.Options by id
}

// Change is one edit. Op: rename (Name), option (Slot: option id, Type: value), cpu, memory (Value),
// addDisk (SizeGiB, Type: bus), nicModel (Slot, Type), nicVMnet (Slot, Name), nicMAC (Slot, Name), growDisk (Slot, SizeGiB), remove (Slot),
// addCD (Image), setCD (Slot, Image), addNIC (Type), setNIC (Slot, Type), consolePointer.
type Change struct {
	Op, Slot, Type, Image, Name string
	Value, SizeGiB              int
}

func diskPath(vmxPath, file string) string {
	if filepath.IsAbs(file) {
		return file
	}
	return filepath.Join(filepath.Dir(vmxPath), file)
}

func diskBytes(path string) int64 {
	head, _ := diskHead(path)
	size, _ := vmx.DiskBytes(head)
	return size
}

func (s *Service) Config(id string) (Config, string) {
	m, ok := s.find(id)
	if !ok {
		return Config{}, "notFound"
	}
	f, err := readVMX(m.Path)
	if err != nil {
		slog.Warn("read vmx", "vm", m.Name, "error", err)
		return Config{}, "unavailable"
	}
	h := f.Hardware()
	c := Config{CPU: h.CPU, MemoryMiB: h.MemoryMiB, Firmware: h.Firmware, CDs: h.CDs, NICs: h.NICs, Options: f.OptionValues()}
	for _, d := range h.Disks {
		c.Disks = append(c.Disks, DiskView{d.Slot, d.File, diskBytes(diskPath(m.Path, d.File))})
	}
	return c, ""
}

type diskJob struct {
	file string
	gib  int
}

// Apply edits a stopped machine in one step: either every change is written or none is. Growing a disk
// can take hours, so an edit with one goes on in the background: started is true, done gets the
// outcome and UpkeepTask says how it goes.
func (s *Service) Apply(ctx context.Context, id, confirm string, changes []Change, done func(code string)) (started bool, code string) {
	m, ok := s.find(id)
	if !ok {
		return false, "notFound"
	}
	if len(changes) == 0 || len(changes) > maxChanges {
		return false, "invalidSpec"
	}
	renames := slices.ContainsFunc(changes, func(c Change) bool { return c.Op == "rename" })
	// Protection goes by name: a protected machine keeps its name, and no other may take one.
	if renames && s.guard.ProtectedMachine(m) {
		return false, "protected"
	}
	if s.guard.ProtectedMachine(m) && confirm != m.Name {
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
	} else if state != "poweredOff" {
		return false, "stateConflict"
	}
	f, err := readVMX(m.Path)
	if err != nil {
		slog.Warn("read vmx", "vm", m.Name, "error", err)
		return false, "unavailable"
	}
	before := f.String()
	var create, grow []diskJob
	taken := map[string]bool{}
	for _, c := range changes {
		code := s.edit(f, m.Path, c, &create, &grow, taken)
		if code != "" {
			return false, code
		}
	}
	if code := s.consoleAddress(f, m.ID); code != "" {
		return false, code
	}
	if len(grow) > 0 {
		// vmware-vdiskmanager refuses a disk that has snapshots; say so before touching anything.
		list, code := s.driver.Snapshots(ctx, m.Path)
		if code != "" {
			return false, code
		}
		if len(list) > 0 {
			return false, "hasSnapshots"
		}
	}
	write := func() string {
		var made []string
		undo := func() {
			for _, file := range made {
				os.Remove(file)
			}
		}
		for _, j := range create {
			if code := s.driver.CreateDisk(ctx, j.file, j.gib); code != "" {
				undo()
				return code
			}
			made = append(made, j.file)
		}
		for _, j := range grow {
			if code := s.driver.GrowDisk(ctx, j.file, j.gib); code != "" {
				undo()
				return code
			}
		}
		if f.String() != before { // growing alone changes only the disk
			if err := writeVMX(m.Path, f); err != nil {
				slog.Error("write vmx", "vm", m.Name, "error", err)
				undo()
				return writeCode(err)
			}
		}
		s.machines.Refresh(ctx)
		return ""
	}
	if len(grow) == 0 {
		return false, write()
	}
	ctx = context.WithoutCancel(ctx)
	s.background(s.upkeep, id, Task{Action: "growDisk"}, release, done, write)
	return true, ""
}

// edit validates one change against the current hardware and applies it to f.
func (s *Service) edit(f *vmx.File, vmxPath string, c Change, create, grow *[]diskJob, taken map[string]bool) string {
	h := f.Hardware()
	has := func(slot string) bool {
		return slices.ContainsFunc(h.Disks, func(d vmx.Disk) bool { return d.Slot == slot }) ||
			slices.ContainsFunc(h.CDs, func(d vmx.CD) bool { return d.Slot == slot }) ||
			slices.ContainsFunc(h.NICs, func(n vmx.NIC) bool { return n.Slot == slot })
	}
	image := func() (string, string) {
		if c.Image == "" {
			return "", ""
		}
		path, err := s.images.Path(c.Image)
		if err != nil {
			return "", "imageMissing"
		}
		return path, ""
	}
	var err error
	switch c.Op {
	case "rename":
		if !ValidName(c.Name) {
			return "invalidSpec"
		}
		if s.guard.Protected(c.Name) || s.taken(c.Name) {
			return "exists"
		}
		err = f.Set("displayName", c.Name)
	case "option":
		err = f.SetOption(c.Slot, c.Type)
	case "nicModel", "nicVMnet", "nicMAC":
		if !slices.ContainsFunc(h.NICs, func(n vmx.NIC) bool { return n.Slot == c.Slot }) {
			return "invalidSpec"
		}
		switch c.Op {
		case "nicModel":
			err = f.SetNICModel(c.Slot, c.Type)
		case "nicVMnet":
			err = f.SetNICVMnet(c.Slot, c.Name)
		default:
			err = f.SetNICMAC(c.Slot, c.Name)
		}
	case "cpu":
		if c.Value < 1 || c.Value > MaxCPU {
			return "invalidSpec"
		}
		err = f.SetCPU(c.Value)
	case "memory":
		if !memoryOK(c.Value) {
			return "invalidSpec"
		}
		err = f.SetMemory(c.Value)
	case "addDisk":
		if c.SizeGiB < 1 || c.SizeGiB > MaxDiskGiB {
			return "invalidSpec"
		}
		base := filepath.Base(vmxPath)
		base = base[:len(base)-len(filepath.Ext(base))]
		file := ""
		for n := 1; ; n++ {
			file = base + "-" + strconv.Itoa(n) + ".vmdk"
			if _, statErr := os.Stat(filepath.Join(filepath.Dir(vmxPath), file)); statErr != nil && !taken[file] {
				break
			}
		}
		taken[file] = true
		bus := c.Type
		if bus == "" {
			bus = "scsi"
		}
		if !slices.Contains(vmx.Buses, bus) {
			return "invalidSpec"
		}
		if _, err = f.AddDiskOn(file, bus); err == nil {
			*create = append(*create, diskJob{filepath.Join(filepath.Dir(vmxPath), file), c.SizeGiB})
		}
	case "growDisk":
		i := slices.IndexFunc(h.Disks, func(d vmx.Disk) bool { return d.Slot == c.Slot })
		if i < 0 || c.SizeGiB < 1 || c.SizeGiB > MaxDiskGiB {
			return "invalidSpec"
		}
		path := diskPath(vmxPath, h.Disks[i].File)
		if current := diskBytes(path); current > 0 && int64(c.SizeGiB)<<30 <= current {
			return "invalidSpec"
		}
		*grow = append(*grow, diskJob{path, c.SizeGiB})
	case "remove":
		if !has(c.Slot) {
			return "invalidSpec"
		}
		f.Remove(c.Slot)
	case "addCD":
		path, code := image()
		if code != "" {
			return code
		}
		_, err = f.AddCD(path)
	case "setCD":
		path, code := image()
		if code != "" {
			return code
		}
		if !slices.ContainsFunc(h.CDs, func(d vmx.CD) bool { return d.Slot == c.Slot }) {
			return "invalidSpec"
		}
		err = f.SetCD(c.Slot, path)
	case "addNIC":
		_, err = f.AddNIC(c.Type)
	case "consolePointer":
		if on, _, _ := f.Console(); !on {
			return "invalidSpec"
		}
		err = f.SetConsolePointer()
	case "setNIC":
		if !slices.ContainsFunc(h.NICs, func(n vmx.NIC) bool { return n.Slot == c.Slot }) {
			return "invalidSpec"
		}
		err = f.SetNIC(c.Slot, c.Type)
	default:
		return "invalidSpec"
	}
	switch {
	case errors.Is(err, vmx.ErrNoSlot):
		return "noSlot"
	case errors.Is(err, vmx.ErrEncoding):
		return "vmxEncoding"
	case err != nil:
		return "invalidSpec"
	}
	return ""
}

// writeVMX keeps the previous file as .owohost.bak, then replaces it in one rename. The new file keeps
// the old permissions: VMware on Linux marks .vmx files executable.
func writeVMX(path string, f *vmx.File) error {
	if !f.Editable() {
		return vmx.ErrEncoding
	}
	mode := os.FileMode(vmxMode)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if old, err := os.ReadFile(path); err == nil {
		if err := os.WriteFile(path+".owohost.bak", old, 0o640); err != nil {
			return err
		}
	}
	tmp := path + ".owohost.tmp"
	if err := os.WriteFile(tmp, []byte(f.String()), mode); err != nil {
		return err
	}
	// WriteFile applies the umask, and keeps the mode of a leftover temporary file.
	err := os.Chmod(tmp, mode)
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// writeCode is the API's code for how writing a .vmx went.
func writeCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, vmx.ErrEncoding):
		return "vmxEncoding"
	}
	return "saveFailed"
}
