package manage

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleGetsAFreePortAndPassword(t *testing.T) {
	s, d, root, _ := setup(t)
	machineOnDisk(t, s, d, root)
	// Another machine already uses the first console port.
	other := filepath.Join(root, "vms", "Other.vmx")
	os.WriteFile(other, []byte(base+"RemoteDisplay.vnc.enabled = \"TRUE\"\nRemoteDisplay.vnc.port = \"5901\"\n"), 0o600)
	d.registry["b"] = other
	s.machines.Refresh(context.Background())
	ctx := context.Background()

	if _, _, code := s.Console("a"); code != "consoleOff" {
		t.Fatal("console starts off:", code)
	}
	if code := apply(s, ctx, "a", "", []Change{{Op: "option", Slot: "console", Type: "on"}}); code != "" {
		t.Fatal(code)
	}
	port, password, code := s.Console("a")
	if code != "" || port == 5901 || port < firstConsolePort || port > lastConsolePort || len(password) != 8 {
		t.Fatalf("console %d %q %q", port, password, code)
	}
	// Later edits keep the port and password the browser and VMware already know.
	if code := apply(s, ctx, "a", "", []Change{{Op: "cpu", Value: 2}}); code != "" {
		t.Fatal(code)
	}
	if p, pw, _ := s.Console("a"); p != port || pw != password {
		t.Fatalf("console moved to %d %q", p, pw)
	}
	if code := apply(s, ctx, "a", "", []Change{{Op: "option", Slot: "console", Type: "off"}}); code != "" {
		t.Fatal(code)
	}
	if _, _, code := s.Console("a"); code != "consoleOff" {
		t.Fatal(code)
	}
	if _, _, code := s.Console("missing"); code != "notFound" {
		t.Fatal(code)
	}
}

func TestConsoleComesWithItsMouse(t *testing.T) {
	s, d, root, _ := setup(t)
	vmxPath := machineOnDisk(t, s, d, root)
	ctx := context.Background()
	option := func(slot, value string) {
		t.Helper()
		if code := apply(s, ctx, "a", "", []Change{{Op: "option", Slot: slot, Type: value}}); code != "" {
			t.Fatal(code)
		}
	}
	text := func() string {
		b, err := os.ReadFile(vmxPath)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// Without a console there is nothing to add the mouse to.
	if code := apply(s, ctx, "a", "", []Change{{Op: "consolePointer"}}); code != "invalidSpec" {
		t.Fatal(code)
	}
	option("console", "on")
	for _, line := range []string{`mouse.vusb.useBasicMouse = "FALSE"`, `mouse.vusb.enable = "TRUE"`, `usb.present = "TRUE"`, `ehci.present = "TRUE"`} {
		if !strings.Contains(text(), line) {
			t.Fatalf("a new console lacks %s:\n%s", line, text())
		}
	}
	if !s.ConsolePointer("a") {
		t.Fatal("the mouse is there")
	}
	// Taking the USB controller away later is the user's choice: other edits leave it alone.
	option("usb", "off")
	if s.ConsolePointer("a") || strings.Contains(text(), `usb.present = "TRUE"`) {
		t.Fatalf("the controller came back:\n%s", text())
	}
	if code := apply(s, ctx, "a", "", []Change{{Op: "consolePointer"}}); code != "" {
		t.Fatal(code)
	}
	if !s.ConsolePointer("a") {
		t.Fatalf("the mouse was not added:\n%s", text())
	}
	// A controller that is there stays as it is.
	option("usb", "3.1")
	if !s.ConsolePointer("a") || !strings.Contains(text(), `usb_xhci.present = "TRUE"`) {
		t.Fatalf("USB 3.1 changed:\n%s", text())
	}
}

func TestConsoleSkipsPortsInUseOnTheHost(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if listenable(l.Addr().(*net.TCPAddr).Port) {
		t.Fatal("a port someone listens on is not free")
	}
}

func TestCloneLeavesTheConsoleOff(t *testing.T) {
	s, d, root, _ := setup(t)
	vmxPath := machineOnDisk(t, s, d, root)
	ctx := context.Background()
	if code := apply(s, ctx, "a", "", []Change{{Op: "option", Slot: "console", Type: "on"}}); code != "" {
		t.Fatal(code)
	}
	if code := s.Clone(ctx, "a", CloneSpec{Name: "Copy"}, func(string) {}); code != "" {
		t.Fatal(code)
	}
	if task := waitClone(t, s, "a"); task.Code != "" {
		t.Fatal(task)
	}
	copied, _ := os.ReadFile(filepath.Join(root, "vms", "Copy", "Copy.vmx"))
	if strings.Contains(string(copied), "RemoteDisplay") {
		t.Fatalf("a copy must not share the console port and password:\n%s", copied)
	}
	if source, _ := os.ReadFile(vmxPath); !strings.Contains(string(source), "RemoteDisplay.vnc.enabled") {
		t.Fatal("the source keeps its console")
	}
}
