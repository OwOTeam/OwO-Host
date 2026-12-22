package manage

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"owohost/internal/images"
)

// linked makes a machine whose disk continues parent, as vmrun's linked clone does.
func linked(t *testing.T, root, name, parent string) string {
	t.Helper()
	dir := filepath.Join(root, "vms", name)
	os.MkdirAll(dir, 0o750)
	path := filepath.Join(dir, name+".vmx")
	writeFile(path, "displayName = \""+name+"\"\nscsi0:0.present = \"TRUE\"\nscsi0:0.fileName = \""+name+"-cl1.vmdk\"\n")
	writeFile(filepath.Join(dir, name+"-cl1.vmdk"), "KDMV\x00# Disk DescriptorFile\nencoding=\"UTF-8\"\nparentFileNameHint=\""+parent+"\"\n")
	return path
}

func TestLinkedClonesKeepWhatTheyNeed(t *testing.T) {
	s, d, root, _ := setup(t)
	vmxPath := machineOnDisk(t, s, d, root)
	ctx := context.Background()
	dir := filepath.Dir(vmxPath)
	// base froze Lab.vmdk, later froze Lab-000001.vmdk, and the machine now writes Lab-000002.vmdk.
	writeFile(vmxPath, strings.Replace(base, "Lab.vmdk", "Lab-000002.vmdk", 1))
	writeFile(filepath.Join(dir, "Lab-000001.vmdk"), "parentFileNameHint=\"Lab.vmdk\"\n")
	writeFile(filepath.Join(dir, "Lab-000002.vmdk"), "parentFileNameHint=\"Lab-000001.vmdk\"\n")
	d.snaps = []Snapshot{{Name: "base"}, {Name: "later", Depth: 1}}
	clone := linked(t, root, "B", filepath.Join(dir, "Lab.vmdk"))
	gone := filepath.Join(root, "vms", "Gone", "Gone.vmx")
	writeFile(filepath.Join(dir, "Lab.vmsd"), ".encoding = \"UTF-8\"\n"+
		"snapshot0.displayName = \"base\"\nsnapshot0.disk0.fileName = \"Lab.vmdk\"\nsnapshot0.clone0 = \""+clone+"\"\nsnapshot0.clone1 = \""+gone+"\"\n"+
		"snapshot1.displayName = \"later\"\nsnapshot1.disk0.fileName = \"Lab-000001.vmdk\"\n")

	refused := func(why string, want ...string) {
		t.Helper()
		if code := s.Delete(ctx, "a", "Lab"); code != "hasClones" {
			t.Fatal(why, "delete:", code)
		}
		if code := drop(ctx, s, "base", ""); code != "hasClones" {
			t.Fatal(why, "snapshot:", code)
		}
		if got := s.CloneNames("a", "base"); !slices.Equal(got, want) {
			t.Fatal(why, got)
		}
	}
	refused("listed, not registered", "B")
	d.registry["b"] = clone
	s.machines.Refresh(ctx)
	refused("registered", "B")
	// Moved away from where the .vmsd has it: only its disk still tells.
	moved := filepath.Join(root, "elsewhere", "B.vmx")
	os.Rename(filepath.Dir(clone), filepath.Dir(moved))
	d.registry["b"] = moved
	s.machines.Refresh(ctx)
	refused("moved", "B")
	if len(d.calls) != 0 {
		t.Fatal("a refused deletion reached VMware:", d.calls)
	}

	// The later snapshot is not part of what B continues, and a machine that is gone blocks nothing.
	if code := drop(ctx, s, "later", ""); code != "" {
		t.Fatal(code)
	}
	if got := s.CloneNames("b", ""); got != nil {
		t.Fatal("the clone itself can go:", got)
	}
	delete(d.registry, "b")
	os.RemoveAll(filepath.Dir(moved))
	s.machines.Refresh(ctx)
	if code := drop(ctx, s, "base", ""); code != "" {
		t.Fatal(code)
	}
	if code := s.Delete(ctx, "a", "Lab"); code != "" {
		t.Fatal(code)
	}
}

// A second machine in the same folder, with a snapshot of its own, is not a clone.
func TestNeighboursAreNotClones(t *testing.T) {
	s, d, root, _ := setup(t)
	dir := filepath.Dir(machineOnDisk(t, s, d, root))
	writeFile(filepath.Join(dir, "Two.vmx"), "scsi0:0.present = \"TRUE\"\nscsi0:0.fileName = \"Two-000001.vmdk\"\n")
	writeFile(filepath.Join(dir, "Two-000001.vmdk"), "parentFileNameHint=\"Two.vmdk\"\n")
	writeFile(filepath.Join(dir, "Two.vmdk"), "RW 1 SPARSE \"x\"\n")
	d.registry["b"] = filepath.Join(dir, "Two.vmx")
	s.machines.Refresh(context.Background())
	if got := s.CloneNames("a", ""); got != nil {
		t.Fatal(got)
	}
}

// vmrun reads "a/b" as snapshot b below a, so acting on such a name could hit another snapshot.
func TestSnapshotNamesThatArePaths(t *testing.T) {
	s, d, root, _ := setup(t)
	machineOnDisk(t, s, d, root)
	ctx := context.Background()
	d.snaps = []Snapshot{{Name: "a"}, {Name: "b", Depth: 1}, {Name: "a/b"}}
	if code := revert(ctx, s, "a/b", ""); code != "snapshotPath" {
		t.Fatal(code)
	}
	if code := drop(ctx, s, "a/b", ""); code != "snapshotPath" {
		t.Fatal(code)
	}
	if code := s.Clone(ctx, "a", CloneSpec{Name: "Copy", Linked: true, Snapshot: "a/b"}, func(string) {}); code != "snapshotPath" {
		t.Fatal(code)
	}
	if len(d.calls) != 0 {
		t.Fatal(d.calls)
	}
	if code := revert(ctx, s, "b", ""); code != "" {
		t.Fatal(code)
	}
}

func TestDiskWorkRunsInTheBackgroundAndHoldsTheMachine(t *testing.T) {
	for name, start := range map[string]func(*Service, func(string)) (bool, string){
		"shrink": func(s *Service, done func(string)) (bool, string) {
			return s.Maintain(context.Background(), "a", "shrink", "", done)
		},
		"growDisk": func(s *Service, done func(string)) (bool, string) {
			return s.Apply(context.Background(), "a", "", []Change{{Op: "cpu", Value: 3}, {Op: "growDisk", Slot: "scsi0:0", SizeGiB: 4}}, done)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, d, root, _ := setup(t)
			machineOnDisk(t, s, d, root)
			d.working, d.block = make(chan string, 1), make(chan struct{})
			outcome := make(chan string, 1)
			if started, code := start(s, func(code string) { outcome <- code }); !started || code != "" {
				t.Fatal(started, code)
			}
			<-d.working
			if task, _ := s.UpkeepTask("a"); !task.Running || task.Action != name {
				t.Fatalf("%+v", task)
			}
			if code := s.Delete(context.Background(), "a", "Lab"); code != "busy" {
				t.Fatal("the machine must stay held:", code)
			}
			close(d.block)
			if code := <-outcome; code != "" {
				t.Fatal(code)
			}
			if cfg, _ := s.Config("a"); name == "growDisk" && cfg.CPU != 3 {
				t.Fatal("the other changes are written once the disk has grown")
			}
		})
	}
}

// The copy that loses the race for a name must not take the winner's folder with it.
func TestTwoClonesWithTheSameName(t *testing.T) {
	s, d, root, _ := setup(t)
	machineOnDisk(t, s, d, root)
	second := filepath.Join(root, "vms", "Second", "Second.vmx")
	os.MkdirAll(filepath.Dir(second), 0o750)
	writeFile(second, base)
	d.registry["b"] = second
	ctx := context.Background()
	s.machines.Refresh(ctx)
	d.working, d.block = make(chan string, 2), make(chan struct{})
	if code := s.Clone(ctx, "a", CloneSpec{Name: "Copy"}, func(string) {}); code != "" {
		t.Fatal(code)
	}
	<-d.working // vmrun has started and not made the folder yet
	if code := s.Clone(ctx, "b", CloneSpec{Name: "copy"}, func(string) {}); code != "exists" {
		t.Fatal(code)
	}
	n := newMachine("")
	n.Name = "Copy"
	if _, code := s.Create(ctx, n); code != "exists" {
		t.Fatal(code)
	}
	close(d.block)
	if task := waitClone(t, s, "a"); task.Code != "" {
		t.Fatal(task)
	}
	if _, err := os.Stat(filepath.Join(root, "vms", "Copy", "Copy.vmx")); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownEncodingIsLeftAlone(t *testing.T) {
	s, d, root, _ := setup(t)
	vmxPath := machineOnDisk(t, s, d, root)
	ctx := context.Background()
	odd := ".encoding = \"x-mystery\"\n" + base
	writeFile(vmxPath, odd)
	if code := apply(s, ctx, "a", "", []Change{{Op: "addDisk", SizeGiB: 5}}); code != "vmxEncoding" || len(d.disks) != 0 {
		t.Fatal("refused before anything is made:", code, d.disks)
	}
	if code := s.Clone(ctx, "a", CloneSpec{Name: "Copy"}, func(string) {}); code != "vmxEncoding" {
		t.Fatal("a copy would need its addresses changed:", code)
	}
	if raw, _ := os.ReadFile(vmxPath); string(raw) != odd {
		t.Fatalf("%q", raw)
	}
	writeFile(vmxPath, ".encoding = \"windows-1252\"\n"+base)
	if code := apply(s, ctx, "a", "", []Change{{Op: "cpu", Value: 2}}); code != "" {
		t.Fatal(code)
	}
}

// On Windows the image folder may be configured as d:\iso while Workstation wrote D:\ISO.
func TestAMountedImageIsFoundWhateverItsCase(t *testing.T) {
	was := foldPaths
	t.Cleanup(func() { foldPaths = was })
	foldPaths = true
	s, d, root, store := setup(t)
	vmxPath := machineOnDisk(t, s, d, root)
	store.Save("U.iso", strings.NewReader("iso"), 100)
	image := filepath.Join(strings.ToUpper(store.Dir()), "u.ISO")
	writeFile(vmxPath, base+"sata0:0.present = \"TRUE\"\nsata0:0.deviceType = \"cdrom-image\"\nsata0:0.fileName = \""+image+"\"\n")
	if err := s.RemoveImage("U.iso"); err != ErrInUse {
		t.Fatal(err)
	}
	if used := s.Usage([]images.Image{{Name: "U.iso"}}); len(used["U.iso"]) != 1 {
		t.Fatal(used)
	}
}
