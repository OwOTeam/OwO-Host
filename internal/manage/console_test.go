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
