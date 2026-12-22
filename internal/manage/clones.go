package manage

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"owohost/internal/inventory"
	"owohost/internal/vmx"
)

// CloneNames lists the machines whose disks continue machine id's: linked clones that stop working
// once it is deleted. With a snapshot, only those that need that snapshot.
func (s *Service) CloneNames(id, snapshot string) []string {
	m, ok := s.find(id)
	if !ok {
		return nil
	}
	return s.clonesOf(m, snapshot)
}

// clonesOf goes by what the files say. The machine's .vmsd names the clones made from each snapshot,
// but keeps the ones that are gone and misses the ones that were moved; the clones' own disks name
// the disk they continue.
func (s *Service) clonesOf(m inventory.Machine, snapshot string) []string {
	folder := filepath.Dir(m.Path)
	var disks, listed []string
	if raw, err := os.ReadFile(strings.TrimSuffix(m.Path, filepath.Ext(m.Path)) + ".vmsd"); err == nil {
		for _, snap := range vmx.Parse(string(raw)).Snapshots() {
			if snapshot == "" || snap.Name == snapshot {
				disks, listed = append(disks, snap.Disks...), append(listed, snap.Clones...)
			}
		}
	}
	if snapshot == "" {
		if f, err := readVMX(m.Path); err == nil {
			for _, d := range f.Hardware().Disks {
				disks = append(disks, d.File)
			}
		}
	}
	var own []os.FileInfo
	for _, d := range disks {
		if info, err := os.Stat(diskPath(m.Path, d)); err == nil {
			own = append(own, info)
		}
	}
	home, _ := os.Stat(folder)
	needs := func(vmxPath string) (needed, sure bool) {
		away := false
		if at, err := os.Stat(filepath.Dir(vmxPath)); err == nil {
			away = !os.SameFile(at, home)
		}
		return continues(vmxPath, func(disk string, info os.FileInfo) bool {
			if slices.ContainsFunc(own, func(o os.FileInfo) bool { return os.SameFile(o, info) }) {
				return true
			}
			// Without a disk to compare, one in this folder counts; and one that no snapshot lists any
			// more goes with the machine too.
			at, err := os.Stat(filepath.Dir(disk))
			return (snapshot == "" || len(own) == 0) && away && err == nil && os.SameFile(at, home)
		})
	}

	var names []string
	seen := []string{m.Path}
	known := func(path string) bool {
		return slices.ContainsFunc(seen, func(p string) bool { return samePath(p, path) })
	}
	for _, other := range s.machines.Snapshot().Machines {
		if known(other.Path) {
			continue
		}
		seen = append(seen, other.Path)
		isListed := slices.ContainsFunc(listed, func(p string) bool { return samePath(p, other.Path) })
		if needed, sure := needs(other.Path); needed || (!sure && isListed && exists(other.Path)) {
			names = append(names, other.Name)
		}
	}
	for _, path := range listed {
		if known(path) || !exists(path) {
			continue
		}
		seen = append(seen, path)
		if needed, sure := needs(path); needed || !sure {
			names = append(names, strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
		}
	}
	slices.Sort(names)
	return names
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// continues follows each disk of a machine to the disks it continues, and reports whether match
// accepts one of them. sure is false when a file on the way could not be read.
func continues(vmxPath string, match func(disk string, info os.FileInfo) bool) (found, sure bool) {
	f, err := readVMX(vmxPath)
	if err != nil {
		return false, false
	}
	sure = true
	for _, d := range f.Hardware().Disks {
		disk := diskPath(vmxPath, d.File)
		// Snapshots of snapshots of clones: long chains exist, endless ones only in damaged files.
		for range 1000 {
			head, err := diskHead(disk)
			if err != nil {
				sure = false
				break
			}
			parent := vmx.DiskParent(head)
			if parent == "" {
				break
			}
			disk = diskPath(disk, parent)
			info, err := os.Stat(disk)
			if err != nil {
				sure = false
				break
			}
			if match(disk, info) {
				return true, true
			}
		}
	}
	return false, sure
}

// diskHead reads the part of a .vmdk that holds its description.
func diskHead(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	head := make([]byte, 64<<10)
	n, err := io.ReadFull(file, head)
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		err = nil
	}
	return head[:n], err
}
