package vmware

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

var processes = "/proc" // tests put a folder of their own here

// vmxProcesses maps each .vmx that a vmware-vmx runs, its last argument, to that process. /proc is
// read rather than "vmrun list" asked, which takes seconds on a busy host.
func vmxProcesses() (map[string]int, error) {
	entries, err := os.ReadDir(processes)
	if err != nil {
		return nil, err
	}
	running := map[string]int{}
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
		if filepath.Base(args[0]) == "vmware-vmx" {
			running[args[len(args)-1]] = pid
		}
	}
	return running, nil
}

// endProcess sends SIGTERM to the vmware-vmx that runs vmxPath.
func endProcess(vmxPath string) (string, error) {
	running, err := vmxProcesses()
	if err != nil {
		return "upstreamError", err
	}
	pid, found := running[vmxPath]
	if !found {
		return "notFound", nil
	}
	if err := signal(pid, syscall.SIGTERM); err != nil {
		return "upstreamError", err
	}
	return "", nil
}

var signal = syscall.Kill
