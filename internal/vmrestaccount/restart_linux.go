package vmrestaccount

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// How long vmrest may take to end. With a power change waiting on a machine it has taken minutes.
var restartGrace = 10 * time.Second

// Tests put their own in place of these.
var running, kill = ours, syscall.Kill

// Restart ends vmrest so that systemd starts it again, with a new account or without what it was
// waiting on. It only touches the one owohost-vmrest.service runs, which comes back by itself;
// running machines are not affected. false means nothing was restarted.
func Restart() bool {
	ending := slices.DeleteFunc(running(), func(pid int) bool { return kill(pid, syscall.SIGTERM) != nil })
	if len(ending) == 0 {
		return false
	}
	left := func() []int {
		return slices.DeleteFunc(running(), func(pid int) bool { return !slices.Contains(ending, pid) })
	}
	for deadline := time.Now().Add(restartGrace); time.Now().Before(deadline); time.Sleep(restartGrace / 50) {
		if len(left()) == 0 {
			return true
		}
	}
	for _, pid := range left() {
		kill(pid, syscall.SIGKILL)
	}
	return true
}

// ours lists the processes of the vmrest that owohost-vmrest.service runs.
func ours() (pids []int) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		comm, _ := os.ReadFile("/proc/" + e.Name() + "/comm")
		if strings.TrimSpace(string(comm)) != "vmrest" {
			continue
		}
		// A process that has ended but is not reaped yet has no command line.
		cmdline, _ := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		group, _ := os.ReadFile("/proc/" + e.Name() + "/cgroup")
		if len(cmdline) > 0 && strings.Contains(string(group), "owohost-vmrest.service") {
			pids = append(pids, pid)
		}
	}
	return pids
}
