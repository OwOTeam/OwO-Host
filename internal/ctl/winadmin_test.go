package ctl

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The firewall service runs as SYSTEM, so its program must live where the user cannot replace it,
// and installing it needs an elevated owohostctl.
func TestWindowsAdminServiceIsInstalledFromProgramFiles(t *testing.T) {
	f := newWin(t)
	if err := f.w.SetAdmin(true); err == nil || !strings.Contains(err.Error(), "管理员") {
		t.Fatalf("not elevated: %v", err)
	}
	f.w.elevated = func() bool { return true }
	f.w.programFiles, f.w.programData = t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Dir(f.w.Paths().Binary), 0o755)
	os.WriteFile(f.w.Paths().Binary, []byte("panel v2"), 0o755)
	if err := f.w.SetAdmin(true); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(f.w.programFiles, "OwOHost", "owohost-admin.exe")
	if raw, _ := os.ReadFile(program); string(raw) != "panel v2" {
		t.Fatalf("the program is copied, not run from the user's folder: %q", raw)
	}
	want := `sc.exe config OwOHostAdmin binPath= "` + program + `" admin-agent -user "PC\me" -panel-port 8780 start= auto`
	if !slices.ContainsFunc(f.rec.calls, func(c string) bool { return strings.HasPrefix(c, want) }) || !slices.Contains(f.rec.calls, "sc.exe start OwOHostAdmin") {
		t.Fatalf("%v", f.rec.calls)
	}
	if err := f.w.SetAdmin(false); err != nil || !slices.Contains(f.rec.calls, "sc.exe delete OwOHostAdmin") {
		t.Fatalf("%v %v", err, f.rec.calls)
	}
}
