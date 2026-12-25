package ctl

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"owohost/deploy"
)

// At host shutdown a machine with Tools is shut down and any other is suspended.
func TestStopGuestsSuspendsMachinesWithoutTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script")
	}
	dir := t.TempDir()
	script, err := deploy.Linux.ReadFile("linux/stop-guests.sh")
	if err != nil {
		t.Fatal(err)
	}
	vmrun, calls := filepath.Join(dir, "vmrun"), filepath.Join(dir, "calls")
	os.WriteFile(filepath.Join(dir, "stop-guests.sh"), script, 0o700)
	os.WriteFile(vmrun, []byte(`#!/bin/sh
case $3 in
list) printf 'Total running VMs: 2\n/vm/with tools.vmx\n/vm/bare.vmx\n' ;;
checkToolsState) echo "a library warning"; case $4 in */bare.vmx) echo unknown ;; *) echo running ;; esac ;;
*) shift 2; echo "$*" >>"`+calls+`" ;;
esac
`), 0o700)
	command := exec.Command("/bin/sh", filepath.Join(dir, "stop-guests.sh"))
	command.Env = append(os.Environ(), "VMRUN="+vmrun)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	data, _ := os.ReadFile(calls)
	got := strings.Split(strings.TrimSpace(string(data)), "\n")
	slices.Sort(got)
	if want := []string{"stop /vm/with tools.vmx soft", "suspend /vm/bare.vmx hard"}; !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
}
