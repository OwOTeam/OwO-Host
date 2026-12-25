package manage

import (
	"compress/gzip"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"owohost/internal/images"
)

func saveInstaller(t *testing.T, store *images.Store, name string) {
	t.Helper()
	f, err := os.Open("../winsetup/testdata/win11.iso.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(name, io.Reader(r), 16<<20); err != nil {
		t.Fatal(err)
	}
}

func windowsMachine() NewMachine {
	return NewMachine{Name: "Win", Guest: windows11, Firmware: "efi", Network: "nat", CPU: 2, MemoryMiB: 4096, DiskGiB: 64,
		Image: "win11.iso", Acknowledged: true, Windows: &WindowsSetup{Edition: 6, User: "tom"}}
}

func TestCreateWindows11Unattended(t *testing.T) {
	s, d, root, store := setup(t)
	saveInstaller(t, store, "win11.iso")
	id, code := s.Create(context.Background(), windowsMachine())
	if code != "" {
		t.Fatal(code)
	}
	dir := filepath.Join(root, "vms", "Win")
	f, err := readVMX(filepath.Join(dir, "Win.vmx"))
	if err != nil {
		t.Fatal(err)
	}
	h := f.Hardware()
	if len(h.CDs) != 2 || !strings.HasSuffix(h.CDs[0].Image, "win11.iso") || h.CDs[1].Image != answerDisc {
		t.Fatalf("drives: %+v", h.CDs)
	}
	if o := f.OptionValues(); !f.ConsolePointer() || o["secureBoot"] != "on" || o["console"] != "on" || h.Firmware != "efi" || h.Disks[0].Slot != "nvme0:0" {
		t.Fatalf("%v %+v", o, h)
	}
	if v, _ := f.Get("hpet0.present"); v != "TRUE" {
		t.Fatal("without the HPET timer Windows 11 often hangs while starting")
	}
	disc, err := os.ReadFile(filepath.Join(dir, answerDisc))
	if err != nil || !strings.Contains(string(disc), "<Value>6</Value>") {
		t.Fatal("the answer disc is missing or for another edition", err)
	}
	if port, password, code := s.Console(id); code != "" || port == 0 || password == "" {
		t.Fatal("the console the panel presses the key through is not set up:", code)
	}

	// A copy must not point at the original's disc.
	copied := filepath.Join(root, "copy.vmx")
	writeFile(copied, f.String())
	if code := freshAddresses(copied); code != "" {
		t.Fatal(code)
	}
	if c, _ := readVMX(copied); len(c.Hardware().CDs) != 1 {
		t.Fatal("the copy keeps the answer disc")
	}

	if code := s.Delete(context.Background(), id, "Win"); code != "" {
		t.Fatal(code)
	}
	if _, err := os.Stat(filepath.Join(dir, answerDisc)); !os.IsNotExist(err) {
		t.Fatal("deleting the machine left its answer disc", d.calls)
	}
}

func TestCreateWindows11Refusals(t *testing.T) {
	s, d, _, store := setup(t)
	saveInstaller(t, store, "win11.iso")
	store.Save("other.iso", strings.NewReader("iso"), 100)
	for name, tc := range map[string]struct {
		change func(*NewMachine)
		code   string
	}{
		"limits not accepted":           {func(n *NewMachine) { n.Acknowledged = false }, "limitsNotAccepted"},
		"by hand, limits not accepted":  {func(n *NewMachine) { n.Acknowledged, n.Windows = false, nil }, "limitsNotAccepted"},
		"BIOS":                          {func(n *NewMachine) { n.Firmware = "bios" }, "invalidSpec"},
		"no image":                      {func(n *NewMachine) { n.Image = "" }, "invalidSpec"},
		"small disk":                    {func(n *NewMachine) { n.DiskGiB = 63 }, "invalidSpec"},
		"little memory":                 {func(n *NewMachine) { n.MemoryMiB = 2048 }, "invalidSpec"},
		"one processor":                 {func(n *NewMachine) { n.CPU = 1 }, "invalidSpec"},
		"bad user":                      {func(n *NewMachine) { n.Windows.User = "Administrator" }, "invalidSpec"},
		"edition not in the image":      {func(n *NewMachine) { n.Windows.Edition = 3 }, "invalidSpec"},
		"another system's image":        {func(n *NewMachine) { n.Image = "other.iso" }, "notWindows11"},
		"unattended for another system": {func(n *NewMachine) { n.Guest = "ubuntu-64" }, "invalidSpec"},
	} {
		n := windowsMachine()
		tc.change(&n)
		if _, code := s.Create(context.Background(), n); code != tc.code {
			t.Errorf("%s: %q", name, code)
		}
	}
	if len(d.disks) != 0 {
		t.Error("a refused machine left files:", d.disks)
	}
	byHand := windowsMachine()
	byHand.Windows = nil
	if _, code := s.Create(context.Background(), byHand); code != "" {
		t.Error("installing by hand:", code)
	}
}

func TestStartInstallPowersOnAndReachesTheConsole(t *testing.T) {
	s, _, _, store := setup(t)
	saveInstaller(t, store, "win11.iso")
	id, code := s.Create(context.Background(), windowsMachine())
	if code != "" {
		t.Fatal(code)
	}
	port, _, _ := s.Console(id)
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if code := s.StartInstall(context.Background(), id); code != "" {
		t.Fatal(code)
	}
	l.(*net.TCPListener).SetDeadline(time.Now().Add(10 * time.Second))
	conn, err := l.Accept()
	if err != nil {
		t.Fatal("the panel never came to press the key:", err)
	}
	conn.Close()
	if code := s.StartInstall(context.Background(), "gone"); code != "notFound" {
		t.Fatal(code)
	}
}
