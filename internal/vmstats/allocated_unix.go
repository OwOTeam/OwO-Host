//go:build !windows

package vmstats

import (
	"io/fs"
	"syscall"
)

// allocated is what a file takes on disk, which is less than its size when it has holes.
func allocated(info fs.FileInfo) uint64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Blocks) * 512
	}
	return uint64(info.Size())
}
