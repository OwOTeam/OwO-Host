package vmstats

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func writeProc(t *testing.T, root, pid, comm, cmdline, stat string) {
	t.Helper()
	dir := filepath.Join(root, pid)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"comm": comm + "\n", "cmdline": cmdline, "stat": stat} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// stat has 52 fields; utime, stime and starttime are fields 14, 15 and 22.
func stat(pid, comm string, user, system, started int) string {
	fields := make([]string, 0, 60)
	for i := 3; i <= 52; i++ {
		v := "0"
		switch i {
		case 3:
			v = "S"
		case 14:
			v = strconv.Itoa(user)
		case 15:
			v = strconv.Itoa(system)
		case 22:
			v = strconv.Itoa(started)
		}
		fields = append(fields, v)
	}
	return pid + " (" + comm + ") " + strings.Join(fields, " ")
}
func TestProcfsFindsVMByConfigurationPath(t *testing.T) {
	root := t.TempDir()
	vmx := "/vm/my vm.vmx"
	writeProc(t, root, "100", "bash", "bash\x00", stat("100", "bash", 1, 1, 5))
	writeProc(t, root, "200", "vmware-vmx", "/usr/lib/vmware/bin/vmware-vmx\x00-s\x00x=1\x00"+vmx+"\x00",
		stat("200", "vmware-vmx", 150, 50, 777)) // names with spaces in "(comm)" must not break parsing
	writeProc(t, root, "300", "vmware-vmx", "vmware-vmx\x00/vm/other.vmx\x00", stat("300", "vmware-vmx", 9, 9, 8))
	p := newProcfs(root)
	r, err := p.CPUTime(vmx)
	if err != nil || r.Seconds != 2 || r.Instance != "200:777" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := p.CPUTime("/vm/absent.vmx"); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("got %v", err)
	}
}

func TestProcfsDropsAStoppedProcess(t *testing.T) {
	root := t.TempDir()
	writeProc(t, root, "200", "vmware-vmx", "vmware-vmx\x00/vm.vmx\x00", stat("200", "vmware-vmx", 100, 0, 1))
	p := newProcfs(root)
	if _, err := p.CPUTime("/vm.vmx"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, "200")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CPUTime("/vm.vmx"); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("got %v", err)
	}
}
