//go:build !windows

package main

import (
	"os"
	"syscall"
)

// relaunch replaces this process with the program at exe, keeping the process id so
// systemd keeps supervising it. It returns only when that fails.
func relaunch(exe string) error {
	return syscall.Exec(exe, os.Args, os.Environ())
}
