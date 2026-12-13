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
}

func TestRenameKeepsProtection(t *testing.T) {
	s, d, root, _ := setup(t, "Prod")
	vmxPath := machineOnDisk(t, s, d, root)
	d.registry["p"] = filepath.Join(root, "vms", "Prod.vmx")
	s.machines.Refresh(context.Background())
	ctx := context.Background()
	if code := s.Apply(ctx, "p", "Prod", []Change{{Op: "rename", Name: "Other"}}); code != "protected" {
		t.Fatal("a protected machine keeps its name", code)
	}
	if code := s.Apply(ctx, "a", "", []Change{{Op: "rename", Name: "Prod"}}); code != "exists" {
		t.Fatal("no machine may take a protected name", code)
	}
	if code := s.Apply(ctx, "a", "", []Change{{Op: "rename", Name: "bad:name"}}); code != "invalidSpec" {
		t.Fatal(code)
	}
	if code := s.Apply(ctx, "a", "", []Change{{Op: "rename", Name: "Lab 2"}}); code != "" {
		t.Fatal(code)
	}
	data, _ := os.ReadFile(vmxPath)
	if !strings.Contains(string(data), `displayName = "Lab 2"`) {
		t.Fatalf("%s", data)
	}
}

func TestRegisterAndUnregister(t *testing.T) {
	s, d, root, _ := setup(t, "Prod")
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

	d.registry["p"] = filepath.Join(root, "vms", "Prod.vmx")
	s.machines.Refresh(ctx)
	if code := s.Unregister(ctx, "p", "Prod"); code != "protected" {
		t.Fatal(code)
	}
	if code := s.Unregister(ctx, id, ""); code != "confirmRequired" {
		t.Fatal(code)
	}
	if code := s.Unregister(ctx, id, "Moved"); code != "" {
		t.Fatal(code)
	}
	if _, err := os.Stat(vmxPath); err != nil {
		t.Fatal("unregistering keeps the files")
	}
}
