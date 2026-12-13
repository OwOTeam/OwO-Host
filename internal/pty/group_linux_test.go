package pty

import (
	"errors"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func groupGone(t *testing.T, p *PTY) {
	t.Helper()
	group := p.cmd.Process.Pid
	for i := 0; i < 100; i++ {
		if err := unix.Kill(-group, 0); errors.Is(err, unix.ESRCH) {
			t.Logf("group gone after %d ms", i*20)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	out, _ := exec.Command("ps", "-o", "pid,ppid,pgid,sid,stat,cmd", "-g", strconv.Itoa(group)).CombinedOutput()
	t.Fatalf("processes of the terminal are still running:\n%s", out)
}
