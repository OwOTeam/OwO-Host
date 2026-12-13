package host

import (
	"strings"

	"github.com/shirou/gopsutil/v4/disk"
	"golang.org/x/sys/windows"
)

func localVolume(p disk.PartitionStat) bool {
	path, err := windows.UTF16PtrFromString(strings.TrimRight(p.Mountpoint, "\\") + "\\")
	if err != nil {
		return false
	}
	kind := windows.GetDriveType(path)
	return kind == windows.DRIVE_FIXED || kind == windows.DRIVE_REMOVABLE
}

// counterName is the volume's key in the I/O counters: the drive letter, such as "C:".
func counterName(v Volume) string { return strings.TrimRight(v.Path, "\\") }
