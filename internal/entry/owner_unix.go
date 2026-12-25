//go:build !windows

package entry

import (
	"os"
	"syscall"
)

// ownerOf gives an open file the owner of dir: written by root, it must still belong to the panel's
// user.
func ownerOf(dir string, f *os.File) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) == os.Getuid() {
		return nil
	}
	return f.Chown(int(st.Uid), int(st.Gid))
}
