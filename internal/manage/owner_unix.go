//go:build !windows

package manage

import (
	"os"
	"path/filepath"
	"syscall"
)

// panelUser is the user the panel and the virtual machines run as. Tests replace it.
var panelUser = os.Geteuid

// trusted says whether the .vmx at path is the panel user's own: the file, a link in its place, and
// the folder, which may also be root's. A .vmx decides what of the host its machine can reach, so
// one that another user could have written is not registered.
func trusted(path string) bool {
	owner := func(info os.FileInfo, err error) int {
		if err != nil {
			return -1
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			return int(st.Uid)
		}
		return -1
	}
	own := panelUser()
	folder := owner(os.Stat(filepath.Dir(path)))
	return owner(os.Lstat(path)) == own && owner(os.Stat(path)) == own && (folder == own || folder == 0)
}
