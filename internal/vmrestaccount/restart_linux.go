package vmrestaccount

import (
	"os"
	"strconv"
	"strings"
	"syscall"
)

// Restart ends vmrest so that systemd starts it again with the new account. It only touches the one
// owohost-vmrest.service runs, which comes back by itself; running machines are not affected. false
// means nothing was restarted.
func Restart() bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	restarted := false
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		comm, _ := os.ReadFile("/proc/" + e.Name() + "/comm")
		if strings.TrimSpace(string(comm)) != "vmrest" {
			continue
		}
		group, _ := os.ReadFile("/proc/" + e.Name() + "/cgroup")
		if strings.Contains(string(group), "owohost-vmrest.service") && syscall.Kill(pid, syscall.SIGTERM) == nil {
			restarted = true
		}
	}
	return restarted
}
