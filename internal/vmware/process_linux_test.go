package vmware

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Only the vmware-vmx that runs this .vmx is ended.
func TestEndProcess(t *testing.T) {
	dir, kill := processes, signal
	defer func() { processes, signal = dir, kill }()
	processes = t.TempDir()
	for pid, args := range map[string]string{
		"11": "/usr/lib/vmware/bin/vmware-vmx\x00-s\x00x=y\x00/vm/Other.vmx\x00",
		"12": "/usr/bin/vim\x00/vm/Lab.vmx\x00",
		"13": "/usr/lib/vmware/bin/vmware-vmx\x00-s\x00x=y\x00/vm/Lab.vmx\x00",
	} {
		os.Mkdir(filepath.Join(processes, pid), 0o700)
		os.WriteFile(filepath.Join(processes, pid, "cmdline"), []byte(args), 0o600)
	}
	var ended []int
	signal = func(pid int, s syscall.Signal) error {
		if s != syscall.SIGTERM {
			t.Error("signal", s)
		}
		ended = append(ended, pid)
		return nil
	}
	if code, err := endProcess("/vm/Lab.vmx"); code != "" || err != nil || len(ended) != 1 || ended[0] != 13 {
		t.Fatal(code, err, ended)
	}
	if code, _ := endProcess("/vm/None.vmx"); code != "notFound" {
		t.Fatal(code)
	}
}
