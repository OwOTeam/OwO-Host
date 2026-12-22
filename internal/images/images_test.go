package images

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidName(t *testing.T) {
	for _, ok := range []string{"debian-13.iso", "Windows 10 (中文).ISO"} {
		if !ValidName(ok) {
			t.Errorf("%q should be accepted", ok)
		}
	}
	for _, bad := range []string{"", "a.img", "../a.iso", `a\b.iso`, "a/b.iso", ".hidden.iso", "a..b.iso", `a"b.iso`, " a.iso", "a\n.iso", strings.Repeat("x", 120) + ".iso"} {
		if ValidName(bad) {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestSaveListRemove(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "images"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save("b.iso", strings.NewReader("data"), 10); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("a.iso", strings.NewReader("x"), 10); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("b.iso", strings.NewReader("again"), 10); !errors.Is(err, ErrExists) {
		t.Fatal("overwrite must be refused:", err)
	}
	if err := s.Save("c.iso", strings.NewReader("12345678901"), 10); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	if err := s.Save("e.iso", strings.NewReader(""), 10); err == nil {
		t.Fatal("an empty file is no image")
	}
	// Refused and failed uploads leave nothing behind, and strays are not listed.
	os.WriteFile(filepath.Join(s.Dir(), "notes.txt"), []byte("x"), 0o600)
	list, err := s.List()
	if err != nil || len(list) != 2 || list[1].Name != "b.iso" || list[1].Size != 4 {
		t.Fatalf("%+v %v", list, err)
	}
	entries, _ := os.ReadDir(s.Dir())
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			t.Fatal("unfinished upload left behind:", e.Name())
		}
	}
	if err := s.Remove("../x.iso"); !errors.Is(err, ErrName) {
		t.Fatal(err)
	}
	if err := s.Remove("b.iso"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Path("b.iso"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestUploadsCutOffByAStopAreRemoved(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".upload-0a1b2c.part", ".upload-notes.txt", "debian.iso"} {
		os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600)
	}
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 2 || left[0].Name() != ".upload-notes.txt" || left[1].Name() != "debian.iso" {
		t.Fatal(left)
	}
}
