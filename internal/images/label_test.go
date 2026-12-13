package images

import (
	"os"
	"path/filepath"
	"testing"
)

// iso writes the first 17 sectors of an image with a primary volume descriptor carrying label.
func iso(t *testing.T, label string) string {
	t.Helper()
	data := make([]byte, 18*2048)
	pvd := data[16*2048:]
	pvd[0] = 1
	copy(pvd[1:6], "CD001")
	copy(pvd[40:72], []byte(label + "                                ")[:32])
	end := data[17*2048:]
	end[0] = 255
	copy(end[1:6], "CD001")
	path := filepath.Join(t.TempDir(), "x.iso")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLabel(t *testing.T) {
	if got := Label(iso(t, "Debian 13.0.0 amd64 n")); got != "Debian 13.0.0 amd64 n" {
		t.Fatalf("got %q", got)
	}
	empty := filepath.Join(t.TempDir(), "empty.iso")
	os.WriteFile(empty, []byte("not an image"), 0o600)
	if got := Label(empty); got != "" {
		t.Fatalf("got %q", got)
	}
	if Label(filepath.Join(t.TempDir(), "missing.iso")) != "" {
		t.Fatal("a missing file has no label")
	}
}
