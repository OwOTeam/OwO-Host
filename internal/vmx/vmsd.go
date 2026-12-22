package vmx

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Snapshot is one entry of a .vmsd file, Workstation's list of a machine's snapshots. Disks are the
// files the snapshot froze, Clones the .vmx files of the linked clones made from it; VMware keeps
// clones listed after they are gone.
type Snapshot struct {
	Name          string
	Disks, Clones []string
}

var snapshotKey = regexp.MustCompile(`(?i)^snapshot(\d+)\.(displayName|disk\d+\.fileName|clone\d+)$`)

// Snapshots reads the entries of a .vmsd file, which has the same format as a .vmx.
func (f *File) Snapshots() []Snapshot {
	found := map[int]*Snapshot{}
	for _, line := range f.lines {
		key, raw, ok := split(line)
		m := snapshotKey.FindStringSubmatch(key)
		if !ok || m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		s := found[n]
		if s == nil {
			s = &Snapshot{}
			found[n] = s
		}
		value := decode(raw, f.page)
		switch kind := strings.ToLower(m[2]); {
		case kind == "displayname":
			s.Name = value
		case strings.HasPrefix(kind, "disk"):
			s.Disks = append(s.Disks, value)
		case value != "":
			s.Clones = append(s.Clones, value)
		}
	}
	numbers := make([]int, 0, len(found))
	for n := range found {
		numbers = append(numbers, n)
	}
	slices.Sort(numbers)
	out := make([]Snapshot, 0, len(found))
	for _, n := range numbers {
		out = append(out, *found[n])
	}
	return out
}

var (
	parentHint   = regexp.MustCompile(`(?m)^parentFileNameHint="([^"\r\n]*)"`)
	diskEncoding = regexp.MustCompile(`(?m)^encoding="([^"\r\n]*)"`)
)

// DiskParent is the disk that the disk with this head continues: a snapshot's disk or, for a linked
// clone, one of the machine it was cloned from. "" means it stands alone.
func DiskParent(head []byte) string {
	m := parentHint.FindSubmatch(head)
	if m == nil {
		return ""
	}
	page := pageUTF8
	if e := diskEncoding.FindSubmatch(head); e != nil {
		page = pageOf(string(e[1]))
	}
	return decode(string(m[1]), page)
}
