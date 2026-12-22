package manage

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// waitClone waits for the clone started from id to end and returns its outcome.
func waitClone(t *testing.T, s *Service, id string) Task {
	t.Helper()
	for range 200 {
		if task, ok := s.CloneTask(id); ok && !task.Running {
			return task
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the clone never ended")
	return Task{}
}

func TestClone(t *testing.T) {
	s, d, root, _ := setup(t, "Prod")
	machineOnDisk(t, s, d, root)
	ctx := context.Background()
	noop := func(string) {}
	for _, tc := range []struct {
		spec CloneSpec
		code string
	}{
		{CloneSpec{Name: "bad/name"}, "invalidSpec"},
		{CloneSpec{Name: "Copy", Linked: true}, "invalidSpec"}, // a linked clone needs a snapshot
		{CloneSpec{Name: "Lab"}, "exists"},
		{CloneSpec{Name: "Prod"}, "exists"}, // a copy may not take a protected name
		{CloneSpec{Name: "Copy", Snapshot: "missing"}, "notFound"},
	} {
		if code := s.Clone(ctx, "a", tc.spec, noop); code != tc.code {
			t.Errorf("%+v: got %q, want %q", tc.spec, code, tc.code)
		}
	}
	d.state = "poweredOn"
	if code := s.Clone(ctx, "a", CloneSpec{Name: "Copy"}, noop); code != "stateConflict" {
		t.Fatal("only a stopped machine is copied", code)
	}
	d.state = "poweredOff"
	if len(d.calls) != 0 {
		t.Fatal("a refused clone reached VMware:", d.calls)
	}

	// A failed copy leaves nothing behind.
	d.failAfter = "clone"
	var outcome string
	if code := s.Clone(ctx, "a", CloneSpec{Name: "Broken"}, func(c string) { outcome = c }); code != "" {
		t.Fatal(code)
	}
	if task := waitClone(t, s, "a"); task.Code != "upstreamError" || outcome != "upstreamError" {
		t.Fatal(task)
	}
	if _, err := os.Stat(filepath.Join(root, "vms", "Broken")); !os.IsNotExist(err) {
		t.Fatal("the half-made copy must be removed")
	}

	d.failAfter = ""
	d.snaps = []Snapshot{{Name: "base"}}
	if code := s.Clone(ctx, "a", CloneSpec{Name: "Copy", Linked: true, Snapshot: "base"}, noop); code != "" {
		t.Fatal(code)
	}
	if task := waitClone(t, s, "a"); task.Code != "" {
		t.Fatal(task)
	}
	if !strings.Contains(strings.Join(d.calls, "|"), "clone Copy.vmx linked=true snapshot=base name=Copy") {
		t.Fatal(d.calls)
	}
	if _, ok := d.registry["idCopy.vmx"]; !ok {
		t.Fatal("the copy is registered", d.registry)
	}
	copied, _ := os.ReadFile(filepath.Join(root, "vms", "Copy", "Copy.vmx"))
	if strings.Contains(string(copied), "00:50:56:3a:00:42") || !strings.Contains(string(copied), `ethernet0.addressType = "generated"`) {
		t.Fatalf("a copy must not share the source's fixed MAC address:\n%s", copied)
	}
}

func TestRenameKeepsProtection(t *testing.T) {
	s, d, root, _ := setup(t, "Prod")
	vmxPath := machineOnDisk(t, s, d, root)
	d.registry["p"] = filepath.Join(root, "vms", "Prod.vmx")
	s.machines.Refresh(context.Background())
	ctx := context.Background()
	if code := apply(s, ctx, "p", "Prod", []Change{{Op: "rename", Name: "Other"}}); code != "protected" {
		t.Fatal("a protected machine keeps its name", code)
	}
	if code := apply(s, ctx, "a", "", []Change{{Op: "rename", Name: "Prod"}}); code != "exists" {
		t.Fatal("no machine may take a protected name", code)
	}
	if code := apply(s, ctx, "a", "", []Change{{Op: "rename", Name: "bad:name"}}); code != "invalidSpec" {
		t.Fatal(code)
	}
	if code := apply(s, ctx, "a", "", []Change{{Op: "rename", Name: "Lab 2"}}); code != "" {
		t.Fatal(code)
	}
	data, _ := os.ReadFile(vmxPath)
	if !strings.Contains(string(data), `displayName = "Lab 2"`) {
		t.Fatalf("%s", data)
	}
}

func TestRegisterExisting(t *testing.T) {
	s, _, root, _ := setup(t)
	ctx := context.Background()
	dir := filepath.Join(root, "vms", "Moved")
	os.MkdirAll(dir, 0o750)
	vmxPath := filepath.Join(dir, "Moved.vmx")
	os.WriteFile(vmxPath, []byte(base), 0o600)
	outside := filepath.Join(root, "Elsewhere.vmx")
	os.WriteFile(outside, []byte(base), 0o600)
	for path, want := range map[string]string{
		outside:                                 "outsideVMDir",
		"relative/Moved.vmx":                    "outsideVMDir",
		filepath.Join(dir, "..", "..", "x.vmx"): "outsideVMDir",
		filepath.Join(dir, "missing.vmx"):       "notFound",
	} {
		if _, code := s.RegisterExisting(ctx, path); code != want {
			t.Errorf("%s: got %q, want %q", path, code, want)
		}
	}
	id, code := s.RegisterExisting(ctx, vmxPath)
	if code != "" || id == "" {
		t.Fatal(code)
	}
	if _, code := s.RegisterExisting(ctx, vmxPath); code != "exists" {
		t.Fatal("registering twice", code)
	}
}

func TestAdvancedOptionsAndAdapters(t *testing.T) {
	s, d, root, _ := setup(t)
	vmxPath := machineOnDisk(t, s, d, root)
	ctx := context.Background()
	if code := apply(s, ctx, "a", "", []Change{{Op: "option", Slot: "displayName", Type: "x"}}); code != "invalidSpec" {
		t.Fatal("only listed options may be set", code)
	}
	if code := apply(s, ctx, "a", "", []Change{{Op: "nicMAC", Slot: "ethernet0", Name: "00:0c:29:00:00:01"}}); code != "invalidSpec" {
		t.Fatal(code)
	}
	code := apply(s, ctx, "a", "", []Change{
		{Op: "option", Slot: "firmware", Type: "efi"},
		{Op: "option", Slot: "secureBoot", Type: "on"},
		{Op: "option", Slot: "nestedVirtualization", Type: "on"},
		{Op: "nicModel", Slot: "ethernet0", Type: "vmxnet3"},
		{Op: "nicVMnet", Slot: "ethernet0", Name: "VMnet3"},
		{Op: "addDisk", SizeGiB: 5, Type: "nvme"},
	})
	if code != "" {
		t.Fatal(code)
	}
	c, _ := s.Config("a")
	if c.Options["secureBoot"] != "on" || c.Options["nestedVirtualization"] != "on" || c.NICs[0].VMnet != "VMnet3" || c.NICs[0].Model != "vmxnet3" {
		t.Fatalf("%+v", c)
	}
	data, _ := os.ReadFile(vmxPath)
	if !strings.Contains(string(data), "nvme0:0.fileName") {
		t.Fatalf("the new disk goes on NVMe:\n%s", data)
	}
}

func TestMaintenance(t *testing.T) {
	s, d, root, _ := setup(t, "Lab")
	vmxPath := machineOnDisk(t, s, d, root)
	ctx := context.Background()
	if code := maintain(s, ctx, "a", "format", ""); code != "invalidSpec" {
		t.Fatal(code)
	}
	if code := maintain(s, ctx, "a", "upgrade", ""); code != "confirmRequired" {
		t.Fatal("a permanent change to a protected machine needs its name", code)
	}
	if code := maintain(s, ctx, "a", "installTools", ""); code != "stateConflict" {
		t.Fatal("tools are installed into a running guest", code)
	}
	d.snaps = []Snapshot{{Name: "s"}}
	if code := maintain(s, ctx, "a", "shrink", "Lab"); code != "hasSnapshots" {
		t.Fatal(code)
	}
	d.snaps = nil
	for _, action := range []string{"defragment", "shrink", "upgrade"} {
		if code := maintain(s, ctx, "a", action, "Lab"); code != "" {
			t.Fatal(action, code)
		}
	}
	if _, err := os.Stat(vmxPath + ".owohost.bak"); err != nil {
		t.Fatal("upgrading keeps the previous .vmx")
	}
	got := strings.Join(d.calls, "|")
	if got != "defragment Lab.vmdk|shrink Lab.vmdk|upgrade Lab.vmx" {
		t.Fatal(got)
	}
}

// twoDisks is Places with a second disk, as the panel has one folder per disk.
type twoDisks struct{ first, second string }

func (d twoDisks) Dir(volume string) (string, string) {
	switch volume {
	case "", "one":
		return d.first, ""
	case "two":
		return d.second, ""
	}
	return "", "noSuchDisk"
}
func (d twoDisks) Contains(path string) bool { return oneFolder(d.second).Contains(path) }

func TestCreateAndCloneOnAChosenDisk(t *testing.T) {
	s, d, root, _ := setup(t)
	machineOnDisk(t, s, d, root)
	other := filepath.Join(root, "disk2")
	s.UsePlaces(twoDisks{filepath.Join(root, "vms"), other})
	ctx := context.Background()

	bad := newMachine("")
	bad.Name, bad.Location = "Elsewhere", "nine"
	if _, code := s.Create(ctx, bad); code != "noSuchDisk" {
		t.Fatal(code)
	}
	n := newMachine("")
	n.Name, n.Location = "OnTwo", "two"
	if _, code := s.Create(ctx, n); code != "" {
		t.Fatal(code)
	}
	if _, err := os.Stat(filepath.Join(other, "OnTwo", "OnTwo.vmx")); err != nil {
		t.Fatal("the machine goes to the chosen disk", err)
	}
	if code := s.Clone(ctx, "a", CloneSpec{Name: "CopyTwo", Location: "two"}, func(string) {}); code != "" {
		t.Fatal(code)
	}
	if task := waitClone(t, s, "a"); task.Code != "" {
		t.Fatal(task)
	}
	if _, err := os.Stat(filepath.Join(other, "CopyTwo", "CopyTwo.vmx")); err != nil {
		t.Fatal("the copy goes to the chosen disk", err)
	}
}
