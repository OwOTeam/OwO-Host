package paneltitle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTitleIsSavedTrimmedAndReadBack(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil || s.Get() != "" {
		t.Fatal(s.Get(), err)
	}
	if got, err := s.Set("  生产机 · Debian  "); err != nil || got != "生产机 · Debian" {
		t.Fatal(got, err)
	}
	again, err := Open(dir)
	if err != nil || again.Get() != "生产机 · Debian" {
		t.Fatal(again.Get(), err)
	}
	if _, err := again.Set(""); err != nil || again.Get() != "" {
		t.Fatal("clearing failed", err)
	}
}

func TestTitleRefusesLongOrControlText(t *testing.T) {
	s, _ := Open(t.TempDir())
	s.Set("keep")
	for _, bad := range []string{strings.Repeat("机", MaxLength+1), "two\nlines", "tab\there"} {
		if _, err := s.Set(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if s.Get() != "keep" {
		t.Fatal("a refused title replaced the old one")
	}
	if _, err := s.Set(strings.Repeat("机", MaxLength)); err != nil {
		t.Fatal(err)
	}
}

func TestDamagedFileStillOpens(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "title.json"), []byte("{not json"), 0o600)
	s, err := Open(dir)
	if err == nil || s == nil || s.Get() != "" {
		t.Fatal(s, err)
	}
}
