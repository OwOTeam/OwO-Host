package vmstats

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"owohost/internal/vmx"
)

// Space is what a VM's files take on the host, by what they are for.
type Space struct {
	Disks     uint64 `json:"disks"`
	Snapshots uint64 `json:"snapshots"`
	Memory    uint64 `json:"memory"` // the files that back or hold the guest's memory
	Other     uint64 `json:"other"`
	Total     uint64 `json:"total"`
	Capacity  uint64 `json:"capacity"` // what the virtual disks can grow to, 0 when unknown
}

// A snapshot continues a disk in "name-000001.vmdk", split ones in "name-000001-s001.vmdk".
var deltaDisk = regexp.MustCompile(`(?i)-\d{6}(-(s|f)\d+)?\.vmdk$`)

func (s *Space) add(name string, bytes uint64) {
	name = strings.ToLower(name)
	switch ext := filepath.Ext(name); {
	case deltaDisk.MatchString(name), ext == ".vmsn", ext == ".vmem" && strings.Contains(name, "-snapshot"):
		s.Snapshots += bytes
	case ext == ".vmdk":
		s.Disks += bytes
	case ext == ".vmem", ext == ".vmss":
		s.Memory += bytes
	default:
		s.Other += bytes
	}
	s.Total += bytes
}

// MeasureSpace adds up the folder of a configuration file, and disks it uses from elsewhere. Sparse
// files count with what they really take.
func MeasureSpace(config string) (Space, error) {
	file, err := readConfig(config)
	if err != nil {
		return Space{}, err
	}
	var space Space
	root := filepath.Dir(config)
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // gone meanwhile, or not readable: the rest still counts
		}
		if d.IsDir() {
			if path != root && holdsMachine(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			space.add(d.Name(), allocated(info))
		}
		return nil
	})
	for _, disk := range file.Hardware().Disks {
		path := disk.File
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		if rel, e := filepath.Rel(root, path); e != nil || strings.HasPrefix(rel, "..") {
			if info, e := os.Stat(path); e == nil {
				space.add(filepath.Base(path), allocated(info))
			}
		}
		space.Capacity += capacity(path)
	}
	return space, err
}

func holdsMachine(dir string) bool {
	return len(filesWith(dir, ".vmx")) > 0
}

// filesWith lists the files in dir with one of these extensions, in the order of the extensions.
// filepath.Glob would take a folder called "Win [11]" for a pattern.
func filesWith(dir string, extensions ...string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, ext := range extensions {
		for _, e := range entries {
			if strings.EqualFold(filepath.Ext(e.Name()), ext) {
				out = append(out, filepath.Join(dir, e.Name()))
			}
		}
	}
	return out
}

func capacity(path string) uint64 {
	file, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer file.Close()
	head := make([]byte, 64<<10)
	n, _ := io.ReadFull(file, head)
	size, _ := vmx.DiskBytes(head[:n])
	return uint64(max(0, size))
}

func readConfig(path string) (*vmx.File, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return vmx.Parse(string(raw)), nil
}

// adapterAddresses are the MAC addresses a running VM uses, lower case.
func adapterAddresses(config string) []string {
	file, err := readConfig(config)
	if err != nil {
		return nil
	}
	var out []string
	for _, nic := range file.Hardware().NICs {
		key := nic.Slot + ".generatedAddress"
		if kind, _ := file.Get(nic.Slot + ".addressType"); strings.EqualFold(kind, "static") {
			key = nic.Slot + ".address"
		}
		if mac, _ := file.Get(key); mac != "" {
			out = append(out, strings.ToLower(mac))
		}
	}
	return out
}
