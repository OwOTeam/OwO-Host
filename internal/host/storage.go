package host

import (
	"context"
	"github.com/shirou/gopsutil/v4/disk"
	"time"
)

type Capacity struct {
	Total   uint64  `json:"total"`
	Used    uint64  `json:"used"`
	Free    uint64  `json:"free"`
	Percent float64 `json:"percent"`
}
type Volume struct {
	Path     string    `json:"path"`
	Type     string    `json:"type"`
	Capacity *Capacity `json:"capacity"`
}
type Storage struct {
	At      time.Time `json:"at"`
	Volumes []Volume  `json:"volumes"`
	Partial bool      `json:"partial"`
}

func ReadStorage(ctx context.Context) Storage {
	parts, err := disk.PartitionsWithContext(ctx, false)
	s := Storage{At: time.Now().UTC(), Partial: err != nil, Volumes: []Volume{}}
	for _, part := range parts {
		if !localVolume(part) {
			continue
		}
		v := Volume{Path: part.Mountpoint, Type: part.Fstype}
		if usage, e := disk.UsageWithContext(ctx, part.Mountpoint); e == nil {
			v.Capacity = &Capacity{usage.Total, usage.Used, usage.Free, usage.UsedPercent}
		} else {
			s.Partial = true
		}
		s.Volumes = append(s.Volumes, v)
	}
	return s
}
