package groups

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestGroupsHoldMachines(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	web, err := s.Create(" 生产 ")
	if err != nil || web.Name != "生产" {
		t.Fatalf("%+v %v", web, err)
	}
	lab, _ := s.Create("Lab")
	for name, want := range map[string]error{"": ErrName, "lab": ErrExists, "a\nb": ErrName} {
		if _, err := s.Create(name); !errors.Is(err, want) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if err := s.Rename(lab.ID, "LAB"); err != nil {
		t.Fatal("a group may change its own name's case:", err)
	}
	if err := s.Move("vm1", "none"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	s.Move("vm1", web.ID)
	s.Move("vm2", lab.ID)
	s.Move("vm2", "")
	again, err := Open(dir)
	if err != nil || len(again.List()) != 2 || again.Of("vm1") != web.ID || again.Of("vm2") != "" {
		t.Fatalf("%v %+v", err, again)
	}
	if err := again.Delete(web.ID); err != nil || again.Of("vm1") != "" || len(again.List()) != 1 {
		t.Fatal("a deleted group lets its machines go")
	}
	os.WriteFile(filepath.Join(dir, "groups.json"), []byte("{"), 0o600)
	if _, err := Open(dir); err == nil {
		t.Fatal("damage must be reported")
	}
}
