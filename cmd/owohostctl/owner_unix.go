//go:build !windows

package main

import (
	"os"
	"syscall"
)

// sameOwner gives file the owner of dir.
func sameOwner(dir, file string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) == os.Getuid() {
		return nil
	}
	return os.Chown(file, int(st.Uid), int(st.Gid))
}
