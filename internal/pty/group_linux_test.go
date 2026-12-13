package pty

import (
	"errors"
	"testing"

	"golang.org/x/sys/unix"
)

func groupGone(t *testing.T, p *PTY) {
	t.Helper()
	if err := unix.Kill(-p.cmd.Process.Pid, 0); !errors.Is(err, unix.ESRCH) {
		t.Fatalf("processes of the terminal are still running: %v", err)
	}
}
