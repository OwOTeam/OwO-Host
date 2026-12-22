// Package manage creates, deletes and reconfigures virtual machines and takes snapshots.
// Every method returns an error code, "" on success, and holds the machine so only one operation runs on it.
package manage

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"owohost/internal/images"
	"owohost/internal/inventory"
	"owohost/internal/vmx"
)

// Driver does the work that only VMware's own tools can do. Codes: "unsupported", "upstreamError", "stateConflict", ...
type Driver interface {
	PowerState(ctx context.Context, id string) (state, code string)
	Register(ctx context.Context, name, vmxPath string) (id, code string)
	Delete(ctx context.Context, id string) (code string)
	CreateDisk(ctx context.Context, file string, gib int) (code string)
	GrowDisk(ctx context.Context, file string, gib int) (code string)
	Snapshots(ctx context.Context, vmxPath string) ([]Snapshot, string)
	TakeSnapshot(ctx context.Context, vmxPath, name string) (code string)
	RevertSnapshot(ctx context.Context, vmxPath, name string) (code string)
	DeleteSnapshot(ctx context.Context, vmxPath, name string) (code string)
	// Clone copies src to dst; linked clones share disks up to snapshot. name is the copy's display name.
	Clone(ctx context.Context, src, dst string, linked bool, snapshot, name string) (code string)
	Upgrade(ctx context.Context, vmxPath string) (code string)
	InstallTools(ctx context.Context, vmxPath string) (code string)
	Defragment(ctx context.Context, disk string) (code string)
	Shrink(ctx context.Context, disk string) (code string)
}

// Places says which folder new machines go to. volume names a disk, "" the default one; a code says
// why there is no folder. Contains reports whether a path lies inside one of the folders.
type Places interface {
	Dir(volume string) (dir, code string)
	Contains(path string) bool
}

// Guard is the power service: it knows protected machines and serializes operations per machine.
type Guard interface {
	Protected(name string) bool
	ProtectedMachine(m inventory.Machine) bool
	Hold(id string) (release func(), ok bool)
	Do(ctx context.Context, m inventory.Machine, action, confirm string) (code string)
}

type Service struct {
	driver   Driver
	guard    Guard
	machines *inventory.Monitor
	images   *images.Store
	vmDir    string // the -vm-dir option, or ""
	places   Places

	mu     sync.Mutex
	tasks  map[string]Task // latest snapshot operation per machine id
	clones map[string]Task // latest clone per source machine id
}

func New(driver Driver, guard Guard, machines *inventory.Monitor, store *images.Store, vmDir string) *Service {
	return &Service{driver: driver, guard: guard, machines: machines, images: store, vmDir: vmDir, places: oneFolder(vmDir), tasks: map[string]Task{}, clones: map[string]Task{}}
}

func (s *Service) VMDir() string { return s.vmDir }

// CanCreate reports whether there is a folder for a new machine.
func (s *Service) CanCreate() bool {
	_, code := s.places.Dir("")
	return code == ""
}

// UsePlaces lets new machines go to any of these folders instead of -vm-dir only.
func (s *Service) UsePlaces(p Places) { s.places = p }

// oneFolder is Places with -vm-dir only.
type oneFolder string

func (f oneFolder) Dir(volume string) (string, string) {
	switch {
	case f == "":
		return "", "noVMDir"
	case volume != "":
		return "", "noSuchDisk"
	}
	return string(f), ""
}

func (f oneFolder) Contains(path string) bool {
	rel, err := filepath.Rel(string(f), path)
	return f != "" && err == nil && rel != "." && !strings.HasPrefix(rel, "..")
}

const (
	MaxCPU       = 64
	MinMemoryMiB = 256
	MaxMemoryMiB = 512 * 1024
	MaxDiskGiB   = 2048
	maxChanges   = 32
	vmxMode      = 0o750 // like VMware's own files, executable for the owner
)

func (s *Service) find(id string) (inventory.Machine, bool) {
	i := slices.IndexFunc(s.machines.Snapshot().Machines, func(m inventory.Machine) bool { return m.ID == id })
	if i < 0 {
		return inventory.Machine{}, false
	}
	return s.machines.Snapshot().Machines[i], true
}

// ValidName allows a name that is safe as a folder and file name on both systems.
func ValidName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 60 || strings.TrimSpace(name) != name || strings.HasSuffix(name, ".") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return false
		}
	}
	return name != "." && !strings.HasPrefix(name, "..")
}

type NewMachine struct {
	Name, Guest, Firmware, Network, Image string
	Location                              string // the disk to create it on, "" for the default
	CPU, MemoryMiB, DiskGiB               int
	Acknowledged                          bool          // the user accepts what Windows 11 lacks without a TPM
	Windows                               *WindowsSetup // nil: the user installs the system
}

func (n NewMachine) valid() bool {
	return ValidName(n.Name) && slices.Contains(Guests, n.Guest) &&
		(n.Firmware == "bios" || n.Firmware == "efi") && vmx.ValidNetwork(n.Network) &&
		n.CPU >= 1 && n.CPU <= MaxCPU && memoryOK(n.MemoryMiB) && n.DiskGiB >= 1 && n.DiskGiB <= MaxDiskGiB
}

func memoryOK(mib int) bool { return mib >= MinMemoryMiB && mib <= MaxMemoryMiB && mib%4 == 0 }

// Create makes the folder, disk and .vmx, then registers the machine. A failure removes what it made.
func (s *Service) Create(ctx context.Context, n NewMachine) (id, code string) {
	if !n.valid() {
		return "", "invalidSpec"
	}
	if code := n.windowsOK(); code != "" {
		return "", code
	}
	image := ""
	if n.Image != "" {
		path, err := s.images.Path(n.Image)
		if err != nil {
			return "", "imageMissing"
		}
		image = path
	}
	var answer []byte
	if n.Windows != nil {
		if answer, code = s.answerFor(n.Image, *n.Windows); code != "" {
			return "", code
		}
	}
	folder, code := s.places.Dir(n.Location)
	if code != "" {
		return "", code
	}
	dir := filepath.Join(folder, n.Name)
	if err := os.MkdirAll(folder, 0o750); err != nil {
		slog.Error("create machine", "error", err)
		return "", "saveFailed"
	}
	if err := os.Mkdir(dir, 0o750); err != nil {
		if os.IsExist(err) {
			return "", "exists"
		}
		slog.Error("create machine", "error", err)
		return "", "saveFailed"
	}
	done := false
	defer func() {
		if !done {
			os.RemoveAll(dir)
		}
	}()
	disk := n.Name + ".vmdk"
	if code := s.driver.CreateDisk(ctx, filepath.Join(dir, disk), n.DiskGiB); code != "" {
		return "", code
	}
	f, err := vmx.New(vmx.Spec{Name: n.Name, Guest: n.Guest, Firmware: n.Firmware, Network: n.Network,
		CPU: n.CPU, MemoryMiB: n.MemoryMiB, DiskFile: disk, Image: image})
	if err != nil {
		return "", "invalidSpec"
	}
	if answer != nil {
		if code := s.prepareWindows(f, dir, answer); code != "" {
			return "", code
		}
	}
	file := filepath.Join(dir, n.Name+".vmx")
	if err := os.WriteFile(file, []byte(f.String()), vmxMode); err != nil {
		slog.Error("create machine", "error", err)
		return "", "saveFailed"
	}
	id, code = s.driver.Register(ctx, n.Name, file)
	if code != "" {
		return "", code
	}
	done = true
	s.machines.Refresh(ctx)
	return id, ""
}

// Delete removes a stopped machine and its files. Protected machines cannot be deleted from here.
func (s *Service) Delete(ctx context.Context, id, confirm string) string {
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
	if code := s.driver.Delete(ctx, id); code != "" {
		return code
	}
	tidyAfterDelete(m.Path)
	s.machines.Refresh(ctx)
	return ""
}

// tidyAfterDelete removes what vmrest leaves behind: the panel's own backup of the .vmx (also under
// its name from before the rename to OwO! Host) and the companion .vmxf and answer disc. The folder goes only if that empties it, so nothing else in it is ever touched.
func tidyAfterDelete(vmxPath string) {
	base := strings.TrimSuffix(vmxPath, filepath.Ext(vmxPath))
	for _, leftover := range []string{vmxPath + ".owohost.bak", vmxPath + ".owohost.tmp", vmxPath + ".owovm.bak", vmxPath + ".owovm.tmp", base + ".vmxf",
		filepath.Join(filepath.Dir(vmxPath), answerDisc)} {
		os.Remove(leftover)
	}
	os.Remove(filepath.Dir(vmxPath))
}

// Usage lists, for each image name, the machines that mount it.
func (s *Service) Usage() map[string][]string {
	used := map[string][]string{}
	for _, m := range s.machines.Snapshot().Machines {
		f, err := readVMX(m.Path)
		if err != nil {
			continue
		}
		for _, cd := range f.Hardware().CDs {
			if cd.Image != "" && filepath.Dir(cd.Image) == s.images.Dir() {
				used[filepath.Base(cd.Image)] = append(used[filepath.Base(cd.Image)], m.Name)
			}
		}
	}
	return used
}

// RemoveImage refuses an image a machine still mounts.
func (s *Service) RemoveImage(name string) error {
	if len(s.Usage()[name]) > 0 {
		return ErrInUse
	}
	return s.images.Remove(name)
}

func readVMX(path string) (*vmx.File, error) {
	if !strings.EqualFold(filepath.Ext(path), ".vmx") {
		return nil, fmt.Errorf("not a .vmx file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return vmx.Parse(string(raw)), nil
}
