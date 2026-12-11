package devices

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestSysfsHotplug(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "usb", "devices")
	if e := os.MkdirAll(dir, 0755); e != nil {
		t.Fatal(e)
	}
	read := func() []Device {
		t.Helper()
		rows, e := scanFS(context.Background(), os.DirFS(root), "usb", nil)
		if e != nil {
			t.Fatal(e)
		}
		return rows
	}
	if len(read()) != 0 {
		t.Fatal("expected empty bus")
	}
	path := filepath.Join(dir, "1-1")
	if e := os.Mkdir(path, 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(path+":1.0", 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(path, "idVendor"), []byte("abcd\n"), 0644); e != nil {
		t.Fatal(e)
	}
	rows := read()
	if len(rows) != 1 || rows[0].Name != "" || rows[0].VendorID != "ABCD" {
		t.Fatal(rows)
	}
	if os.Geteuid() != 0 {
		if e := os.WriteFile(filepath.Join(path, "product"), []byte("private"), 0000); e != nil {
			t.Fatal(e)
		}
		if !read()[0].Permission {
			t.Fatal("missing property permission error")
		}
		if e := os.Chmod(dir, 0000); e != nil {
			t.Fatal(e)
		}
		_, e := scanFS(context.Background(), os.DirFS(root), "usb", nil)
		if restore := os.Chmod(dir, 0755); restore != nil {
			t.Fatal(restore)
		}
		if !errors.Is(e, fs.ErrPermission) {
			t.Fatal(e)
		}
	}
	if e := os.RemoveAll(path); e != nil {
		t.Fatal(e)
	}
	if len(read()) != 0 {
		t.Fatal("device still present")
	}
}
