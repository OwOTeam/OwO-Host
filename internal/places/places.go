// Package places decides where new virtual machines go: one folder per mounted disk. The browser
// names a disk, never a path; only the administrator's setting on the settings page adds a folder.
package places

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// Disk is a mounted volume, as the host sampler reports it.
type Disk struct {
	Path        string // mount point or drive, such as "/mnt/data" or `D:\`
	Total, Free uint64
}

// Place is the folder for new machines on one disk.
type Place struct {
	Volume   string `json:"volume"`
	Dir      string `json:"dir"`
	Total    uint64 `json:"total"`
	Free     uint64 `json:"free"`
	Writable bool   `json:"writable"`
	Default  bool   `json:"default"`
	Source   string `json:"source"` // "custom", "configured" (-vm-dir), "existing" or "suggested"
}

var (
	ErrNoSuchDisk = errors.New("no such disk")
	ErrOffDisk    = errors.New("folder is not on that disk")
	ErrReadOnly   = errors.New("folder cannot be written")
)

// folderName is where machines go on a disk that has none yet.
const folderName = "OwOHost"

// Places computes the folders. Disks lists the mounted volumes and Machines the .vmx files of the
// registered machines; VMDir is the -vm-dir option, or "".
type Places struct {
	Disks    func() []Disk
	Machines func() []string
	VMDir    string
	File     string // where custom folders are kept, or "" to keep none
	// Usage measures a disk that Disks does not list; nil leaves its size out.
	Usage func(path string) (total, free uint64)

	mu sync.Mutex
}

// disks is Disks with drive letters as roots: the system reports "D:", which by itself means the
// current folder on D, not the drive.
func (p *Places) disks() []Disk {
	out := p.Disks()
	for i := range out {
		if v := out[i].Path; v != "" && filepath.VolumeName(v) == v {
			out[i].Path = v + string(filepath.Separator)
		}
	}
	// Disks lists local drives. A -vm-dir on a network share or a mapped drive is a place all the same.
	if filepath.IsAbs(p.VMDir) && volumeOf(p.VMDir, out) == "" {
		share := Disk{Path: filepath.VolumeName(p.VMDir) + string(filepath.Separator)}
		if p.Usage != nil {
			share.Total, share.Free = p.Usage(share.Path)
		}
		out = append(out, share)
	}
	return out
}

func foldCase(p string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}

// within reports whether path is dir or lies below it.
func within(path, dir string) bool {
	path, dir = foldCase(filepath.Clean(path)), foldCase(filepath.Clean(dir))
	if path == dir {
		return true
	}
	if !strings.HasSuffix(dir, string(filepath.Separator)) {
		dir += string(filepath.Separator)
	}
	return strings.HasPrefix(path, dir)
}

// volumeOf is the mount point that holds path: the longest one above it.
func volumeOf(path string, disks []Disk) string {
	best := ""
	for _, d := range disks {
		if within(path, d.Path) && len(d.Path) > len(best) {
			best = d.Path
		}
	}
	return best
}

// writable reports whether a folder can be made in dir, or in the closest folder above it that
// exists. A machine is a folder, and Windows lets users make folders where they cannot make files.
func writable(dir string) bool {
	for {
		info, err := os.Stat(dir)
		if err == nil {
			if !info.IsDir() {
				return false
			}
			probe, err := os.MkdirTemp(dir, ".owohost-probe-*")
			if err != nil {
				return false
			}
			os.Remove(probe)
			return true
		}
		parent := filepath.Dir(dir)
		if !errors.Is(err, os.ErrNotExist) || parent == dir {
			return false
		}
		dir = parent
	}
}

func (p *Places) custom() map[string]string {
	out := map[string]string{}
	if data, err := os.ReadFile(p.File); err == nil {
		json.Unmarshal(data, &out)
	}
	return out
}

// existing is the folder most registered machines of a disk live in: the parent of each machine's folder.
func existing(volume string, disks []Disk, machines []string) string {
	count := map[string]int{}
	for _, vmx := range machines {
		parent := filepath.Dir(filepath.Dir(vmx))
		if filepath.IsAbs(vmx) && volumeOf(vmx, disks) == volume && volumeOf(parent, disks) == volume {
			count[parent]++
		}
	}
	best := ""
	for dir, n := range count {
		if n > count[best] || (n == count[best] && (best == "" || dir < best)) {
			best = dir
		}
	}
	return best
}

// List returns one place per disk, the default first among equals: -vm-dir's disk, else the first
// writable one.
func (p *Places) List() []Place {
	p.mu.Lock()
	custom := p.custom()
	p.mu.Unlock()
	disks, machines := p.disks(), p.Machines()
	out := []Place{}
	for _, d := range disks {
		place := Place{Volume: d.Path, Total: d.Total, Free: d.Free}
		switch {
		case custom[d.Path] != "" && volumeOf(custom[d.Path], disks) == d.Path:
			place.Dir, place.Source = custom[d.Path], "custom"
		case p.VMDir != "" && volumeOf(p.VMDir, disks) == d.Path:
			place.Dir, place.Source = p.VMDir, "configured"
		default:
			place.Dir, place.Source = existing(d.Path, disks, machines), "existing"
			if place.Dir == "" {
				place.Dir, place.Source = filepath.Join(d.Path, folderName), "suggested"
			}
		}
		place.Writable = writable(place.Dir)
		out = append(out, place)
	}
	def := slices.IndexFunc(out, func(x Place) bool { return x.Writable && p.VMDir != "" && within(p.VMDir, x.Dir) })
	if def < 0 {
		def = slices.IndexFunc(out, func(x Place) bool { return x.Writable })
	}
	if def >= 0 {
		out[def].Default = true
	}
	return out
}

// Dir is the folder for a new machine on volume; "" picks the default. The error is a code.
func (p *Places) Dir(volume string) (string, string) {
	list := p.List()
	i := slices.IndexFunc(list, func(x Place) bool { return (volume == "" && x.Default) || (volume != "" && x.Volume == volume) })
	switch {
	case i < 0 && volume == "":
		return "", "noVMDir"
	case i < 0:
		return "", "noSuchDisk"
	case !list[i].Writable:
		return "", "readOnlyDisk"
	}
	return list[i].Dir, ""
}

// Contains reports whether path is inside one of the folders, so an existing machine there may be registered.
func (p *Places) Contains(path string) bool {
	if p.VMDir != "" && within(path, p.VMDir) {
		return true
	}
	return slices.ContainsFunc(p.List(), func(x Place) bool { return within(path, x.Dir) })
}

// Set chooses the folder for a disk, or with dir "" goes back to the automatic one.
func (p *Places) Set(volume, dir string) error {
	disks := p.disks()
	if !slices.ContainsFunc(disks, func(d Disk) bool { return d.Path == volume }) {
		return ErrNoSuchDisk
	}
	if dir != "" {
		dir = filepath.Clean(dir)
		if !filepath.IsAbs(dir) || volumeOf(dir, disks) != volume {
			return ErrOffDisk
		}
		if !writable(dir) {
			return ErrReadOnly
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	custom := p.custom()
	if dir == "" {
		delete(custom, volume)
	} else {
		custom[volume] = dir
	}
	data, err := json.Marshal(custom)
	if err != nil {
		return err
	}
	temp := p.File + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, p.File)
}
