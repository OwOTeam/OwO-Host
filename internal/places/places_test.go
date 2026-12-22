package places

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func setup(t *testing.T) (*Places, string, string) {
	t.Helper()
	root := t.TempDir()
	system, data := filepath.Join(root, "system"), filepath.Join(root, "data")
	os.MkdirAll(system, 0o750)
	os.MkdirAll(data, 0o750)
	return &Places{
		// The second disk is mounted inside the first, as /mnt/data is inside /.
		Disks:    func() []Disk { return []Disk{{Path: root, Total: 100, Free: 10}, {Path: data, Total: 500, Free: 400}} },
		Machines: func() []string { return nil },
		File:     filepath.Join(t.TempDir(), "places.json"),
	}, root, data
}

func at(list []Place, volume string) Place {
	for _, p := range list {
		if p.Volume == volume {
			return p
		}
	}
	return Place{}
}

func TestEachDiskGetsAFolder(t *testing.T) {
	p, root, data := setup(t)
	list := p.List()
	if len(list) != 2 || at(list, data).Dir != filepath.Join(data, "OwOHost") || !at(list, root).Default {
		t.Fatalf("%+v", list)
	}
	// Machines already on a disk decide its folder.
	p.Machines = func() []string {
		return []string{filepath.Join(data, "vms", "a", "a.vmx"), filepath.Join(data, "vms", "b", "b.vmx"), filepath.Join(data, "other", "c", "c.vmx")}
	}
	if got := at(p.List(), data); got.Dir != filepath.Join(data, "vms") || got.Source != "existing" {
		t.Fatalf("%+v", got)
	}
	// -vm-dir wins on its disk and makes that disk the default.
	p.VMDir = filepath.Join(data, "configured")
	got := at(p.List(), data)
	if got.Dir != p.VMDir || got.Source != "configured" || !got.Default {
		t.Fatalf("%+v", got)
	}
}

func TestTheBrowserNamesADiskAndOnlyTheSettingAddsAFolder(t *testing.T) {
	p, root, data := setup(t)
	if dir, code := p.Dir(data); code != "" || dir != filepath.Join(data, "OwOHost") {
		t.Fatal(dir, code)
	}
	if _, code := p.Dir(filepath.Join(data, "OwOHost")); code != "noSuchDisk" {
		t.Fatal("a folder is not a disk", code)
	}
	if err := p.Set(data, filepath.Join(root, "elsewhere")); !errors.Is(err, ErrOffDisk) {
		t.Fatal(err)
	}
	if err := p.Set(data, "relative"); !errors.Is(err, ErrOffDisk) {
		t.Fatal(err)
	}
	if err := p.Set("nope", filepath.Join(data, "x")); !errors.Is(err, ErrNoSuchDisk) {
		t.Fatal(err)
	}
	file := filepath.Join(data, "plain-file")
	os.WriteFile(file, nil, 0o600)
	if err := p.Set(data, filepath.Join(file, "below")); !errors.Is(err, ErrReadOnly) {
		t.Fatal("a folder under a file cannot be made", err)
	}
	custom := filepath.Join(data, "mine")
	if err := p.Set(data, custom); err != nil {
		t.Fatal(err)
	}
	if dir, _ := p.Dir(data); dir != custom {
		t.Fatal(dir)
	}
	if !p.Contains(filepath.Join(custom, "a", "a.vmx")) || p.Contains(filepath.Join(filepath.Dir(root), "a.vmx")) {
		t.Fatal("registering is allowed inside the folders only")
	}
	if err := p.Set(data, ""); err != nil {
		t.Fatal(err)
	}
	if got := at(p.List(), data); got.Source != "suggested" {
		t.Fatalf("%+v", got)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(data, ".owohost-probe-*")); len(leftovers) != 0 {
		t.Fatal("the writability probe must not stay", leftovers)
	}
}

// Windows reports drives without the backslash; the folders must still be absolute.
func TestDriveLettersAreRoots(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("drive letters")
	}
	dir := t.TempDir()
	drive := filepath.VolumeName(dir) // "C:"
	p := &Places{
		Disks:    func() []Disk { return []Disk{{Path: drive}} },
		Machines: func() []string { return nil },
		VMDir:    dir,
		File:     filepath.Join(t.TempDir(), "places.json"),
	}
	got := p.List()[0]
	if got.Volume != drive+`\` || got.Dir != dir || got.Source != "configured" || !got.Default {
		t.Fatalf("%+v", got)
	}
	p.VMDir = ""
	if got := p.List()[0]; got.Dir != drive+`\OwOHost` {
		t.Fatalf("%+v", got)
	}
}

// On Windows the listed disks are local drives, and -vm-dir may be on a share.
func TestAConfiguredFolderOffTheListedDisksIsAPlace(t *testing.T) {
	p, _, data := setup(t)
	p.Disks = func() []Disk { return []Disk{{Path: data, Total: 500, Free: 400}} }
	p.VMDir = filepath.Join(t.TempDir(), "share")
	p.Usage = func(string) (uint64, uint64) { return 900, 800 }
	root := filepath.VolumeName(p.VMDir) + string(filepath.Separator)
	if got := at(p.List(), root); got.Dir != p.VMDir || !got.Default || got.Source != "configured" || got.Free != 800 {
		t.Fatalf("%+v", p.List())
	}
	if dir, code := p.Dir(""); dir != p.VMDir || code != "" {
		t.Fatal(dir, code)
	}
	if dir, code := p.Dir(data); dir != filepath.Join(data, folderName) || code != "" {
		t.Fatal(dir, code)
	}
}
