package entry

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTheFirstStartMakesAnEntryThatSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	g, err := Open(dir)
	if err != nil || Check(g.Path()) != nil {
		t.Fatalf("%v %q", err, g.Path())
	}
	again, _ := Open(dir)
	if again.Path() != g.Path() || again.Token() != g.Token() {
		t.Fatal("the entry changed on restart")
	}
	if info, _ := os.Stat(filepath.Join(dir, FileName)); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
}

// The folder is the panel user's, and owohostctl writes there as root: whatever lies under a name
// that could be guessed is neither followed nor written to.
func TestWritingFollowsNoLinks(t *testing.T) {
	dir, outside := t.TempDir(), filepath.Join(t.TempDir(), "elsewhere")
	for _, name := range []string{FileName, FileName + ".tmp"} {
		if err := os.Symlink(outside, filepath.Join(dir, name)); err != nil {
			t.Skip(err)
		}
	}
	f, err := Write(dir, "my-secret-door")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(outside); err == nil {
		t.Fatal("a link was followed")
	}
	info, err := os.Lstat(filepath.Join(dir, FileName))
	if got, _ := Read(dir); err != nil || !info.Mode().IsRegular() || got != f {
		t.Fatalf("%v %v %+v", err, info, got)
	}
	if left, _ := os.ReadDir(dir); len(left) != 2 {
		t.Fatalf("temporary files stay behind: %v", left)
	}
}

func TestTheCookieWorksOnlyForTheCurrentEntry(t *testing.T) {
	g, _ := Open(t.TempDir())
	old := g.Token()
	if !g.Passed(old) || g.Passed("") || g.Passed("forged") {
		t.Fatal("cookie check")
	}
	if !g.IsEntry("/"+g.Path()) || !g.IsEntry("/"+g.Path()+"/") || g.IsEntry("/") || g.IsEntry("/x"+g.Path()) {
		t.Fatal("entry path")
	}
	if err := g.Change("my-secret-door"); err != nil {
		t.Fatal(err)
	}
	if g.Passed(old) || !g.IsEntry("/my-secret-door") {
		t.Fatal("the old cookie still works after a change")
	}
	for path, want := range map[string]error{"short": ErrInvalid, "has space x": ErrInvalid, "../etc/passwd": ErrInvalid, "Assets": ErrTaken, "settings": ErrTaken, "cleanup": ErrTaken, "schedules": ErrTaken, "backups": ErrTaken, "lighting": ErrTaken} {
		if err := g.Change(path); !errors.Is(err, want) {
			t.Errorf("%q: %v", path, err)
		}
	}
}

func TestAnEmptyEntryTurnsTheGateOff(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, FileName), []byte(`{"path":""}`), 0o600)
	g, err := Open(dir)
	if err != nil || g.Path() != "" || !g.Passed("") || g.IsEntry("/") {
		t.Fatalf("%v %q", err, g.Path())
	}
	os.WriteFile(filepath.Join(dir, FileName), []byte(`{"path":"api"}`), 0o600)
	if _, err := Open(dir); err == nil {
		t.Fatal("a stored entry that is not one passed")
	}
	// Chosen before the page of that name existed: the panel must still start.
	os.WriteFile(filepath.Join(dir, FileName), []byte(`{"path":"schedules","key":"k"}`), 0o600)
	if g, err := Open(dir); err != nil || !g.IsEntry("/schedules") {
		t.Fatal("an entry chosen earlier no longer works:", err)
	}
}

func TestTheFirstStartMakesTheDataDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not", "yet")
	g, err := Open(dir)
	if err != nil || g.Path() == "" {
		t.Fatalf("%v %q", err, g.Path())
	}
}
