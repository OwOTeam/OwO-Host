package host

import (
	"github.com/shirou/gopsutil/v4/disk"
	"path/filepath"
	"strings"
)

func localVolume(p disk.PartitionStat) bool {
	// Loop devices are images such as snaps: always full, and not disks.
	if strings.HasPrefix(p.Device, "/dev/loop") || p.Fstype == "squashfs" {
		return false
	}
	return p.Mountpoint == "/" || strings.HasPrefix(p.Device, "/dev/")
}

// counterName is the volume's key in the I/O counters: the kernel name, such as nvme0n1p2 or dm-0.
func counterName(v Volume) string {
	device := v.Device
	if real, err := filepath.EvalSymlinks(device); err == nil {
		device = real
	}
	return filepath.Base(device)
}
