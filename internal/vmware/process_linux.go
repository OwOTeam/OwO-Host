package vmware

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

var processes = "/proc" // tests put a folder of their own here

// endProcess sends SIGTERM to the vmware-vmx that runs vmxPath, its last argument.
func endProcess(vmxPath string) (string, error) {
	entries, err := os.ReadDir(processes)
	if err != nil {
		return "upstreamError", err
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		cmdline, err := os.ReadFile(filepath.Join(processes, e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
		if filepath.Base(args[0]) != "vmware-vmx" || args[len(args)-1] != vmxPath {
			continue
		}
		if err := signal(pid, syscall.SIGTERM); err != nil {
			return "upstreamError", err
		}
		return "", nil
	}
	return "notFound", nil
}

var signal = syscall.Kill
