package host

import (
	"github.com/shirou/gopsutil/v4/disk"
	"strings"
)

func localVolume(p disk.PartitionStat) bool {
	return p.Mountpoint == "/" || strings.HasPrefix(p.Device, "/dev/")
}
