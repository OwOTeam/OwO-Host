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

func TestSysfsMarksGraphicsCards(t *testing.T) {
	root := t.TempDir()
	for id, class := range map[string]string{"0000:01:00.0": "0x030000", "0000:00:1f.3": "0x040380"} {
		dir := filepath.Join(root, "pci", "devices", id)
		if e := os.MkdirAll(dir, 0755); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(dir, "class"), []byte(class+"\n"), 0644); e != nil {
			t.Fatal(e)
		}
	}
	rows, e := scanFS(context.Background(), os.DirFS(root), "pci", nil)
	if e != nil {
		t.Fatal(e)
	}
	kinds := map[string]string{}
	for _, r := range rows {
		kinds[r.ID] = r.Kind
	}
	if kinds["0000:01:00.0"] != "display" || kinds["0000:00:1f.3"] != "" {
		t.Fatal(kinds)
	}
}

func TestReadHardwareWithoutRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads the whole table")
	}
	h := ReadHardware(t.Context(), nil)
	if _, err := os.Stat(SMBIOSTable); err == nil && h.Memory.Status != "denied" {
		t.Fatalf("status %q, want denied", h.Memory.Status)
	}
	if h.CPU.Threads == 0 || h.Memory.Total == 0 {
		t.Fatalf("no processor or memory: %+v", h)
	}
	helped := ReadHardware(t.Context(), func(context.Context) (Firmware, error) {
		return Firmware{Slots: 2, Modules: []Module{{Bytes: 8 << 30, Type: "DDR4"}}}, nil
	})
	if _, err := os.Stat(SMBIOSTable); err == nil && (helped.Memory.Status != "ready" || len(helped.Memory.Modules) != 1) {
		t.Fatalf("helper not used: %+v", helped.Memory)
	}
}
