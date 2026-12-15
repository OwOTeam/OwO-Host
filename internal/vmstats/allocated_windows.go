package vmstats

import "io/fs"

// allocated is the file's size: Workstation does not write sparse files on Windows.
func allocated(info fs.FileInfo) uint64 { return uint64(info.Size()) }
