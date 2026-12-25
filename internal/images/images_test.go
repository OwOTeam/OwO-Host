package images

import (
	"errors"
	"io"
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

// blocked is an upload whose sender waits: it brings first at once and the rest after release.
// arrived is closed when the store comes back for more, so first is counted by then.
type blocked struct {
	first, rest string
	arrived     chan struct{}
	release     <-chan struct{}
	reads       int
}

func (b *blocked) Read(p []byte) (int, error) {
	b.reads++
	switch b.reads {
	case 1:
		return copy(p, b.first), nil
	case 2:
		close(b.arrived)
		<-b.release
		return copy(p, b.rest), nil
	}
	return 0, io.EOF
}

func TestUploadsAreLimitedInNumberAndSpace(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	room := func(n uint64) func() (uint64, bool) { return func() (uint64, bool) { return n, true } }
	upload := func(name string, size int64, free func() (uint64, bool)) error {
		return s.Upload(name, strings.NewReader(strings.Repeat("x", int(size))), size, 100, free)
	}
	if err := upload("a.iso", 10, room(9)); !errors.Is(err, ErrNoSpace) {
		t.Fatal(err)
	}
	if err := upload("a.iso", 10, room(10)); err != nil {
		t.Fatal(err)
	}
	if err := upload("a.iso", 10, room(0)); !errors.Is(err, ErrExists) {
		t.Fatal("the name is checked first:", err)
	}
	if err := upload("unknown.iso", 10, func() (uint64, bool) { return 0, false }); err != nil {
		t.Fatal("a volume that tells nothing takes uploads:", err)
	}
	release, done := make(chan struct{}), make(chan error, maxUploads)
	for i := range maxUploads {
		r := &blocked{first: "1234", rest: "567890", arrived: make(chan struct{}), release: release}
		go func() { done <- s.Upload(string(rune('p'+i))+".iso", r, 10, 100, room(1000)) }()
		<-r.arrived
		if i == 0 { // 6 bytes of it are still to come
			if err := upload("b.iso", 10, room(15)); !errors.Is(err, ErrNoSpace) {
				t.Fatal("room for a running upload was given away:", err)
			}
			if err := upload("b.iso", 10, room(16)); err != nil {
				t.Fatal("what has arrived is counted twice:", err)
			}
		}
	}
	if err := upload("c.iso", 1, room(1000)); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	close(release)
	for range maxUploads {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if err := upload("c.iso", 1, room(1000)); err != nil {
		t.Fatal("a finished upload gives its place back:", err)
	}
}
