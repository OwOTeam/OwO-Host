package notes

import (
	"errors"
	"strings"
	"testing"
)

func TestNotesPersistAndTrim(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set("vm-1", "  生产环境，勿关  "); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir)
	if err != nil || again.Get("vm-1") != "生产环境，勿关" {
		t.Fatalf("%q %v", again.Get("vm-1"), err)
	}
	if err := again.Set("vm-1", "   "); err != nil || again.Get("vm-1") != "" {
		t.Fatal("empty text must delete the note")
	}
	if reopened, _ := Open(dir); reopened.Get("vm-1") != "" {
		t.Fatal("deletion must be saved")
	}
}

func TestLimitCountsCharactersNotBytes(t *testing.T) {
	s, _ := Open("")
	if err := s.Set("a", strings.Repeat("备", MaxRunes)); err != nil {
		t.Fatalf("exactly the limit must pass: %v", err)
	}
	if err := s.Set("a", strings.Repeat("备", MaxRunes+1)); !errors.Is(err, ErrTooLong) {
		t.Fatalf("got %v", err)
	}
	if s.Get("a") != strings.Repeat("备", MaxRunes) {
		t.Fatal("a rejected note must leave the old one")
	}
}

func TestBrokenFileIsReported(t *testing.T) {
	dir := t.TempDir()
	if err := writeFile(dir, "notes.json", "{not json"); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("a broken notes.json must not be silently replaced")
	}
}

func TestNilStore(t *testing.T) {
	var s *Store
	if s.Get("x") != "" {
		t.Fatal("nil store has no notes")
	}
}

func TestFirstRunCreatesTheDataDirectory(t *testing.T) {
	dir := t.TempDir() + "/not/yet"
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set("vm", "note"); err != nil {
		t.Fatalf("a note must be saved even though the directory did not exist: %v", err)
	}
	if again, _ := Open(dir); again.Get("vm") != "note" {
		t.Fatal("not persisted")
	}
}
