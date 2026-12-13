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
	Device   string    `json:"device,omitempty"`
	Type     string    `json:"type"`
	Capacity *Capacity `json:"capacity"`
	// IO is what the disk read and wrote per second since the previous sample; nil on the first one
	// or when the system does not count it.
	IO *DiskRate `json:"io"`
}

type DiskRate struct {
	Read  float64 `json:"read"`
	Write float64 `json:"write"`
}
type Storage struct {
	At      time.Time `json:"at"`
	Volumes []Volume  `json:"volumes"`
	Partial bool      `json:"partial"`
}

// Usage is the capacity of the volume that holds path, or nil when the system cannot tell.
func Usage(ctx context.Context, path string) *Capacity {
	usage, err := disk.UsageWithContext(ctx, path)
	if err != nil {
		return nil
	}
	return &Capacity{usage.Total, usage.Used, usage.Free, usage.UsedPercent}
}

// ReadStorage lists the mounted local disks with their capacity; a device mounted twice is listed once.
func ReadStorage(ctx context.Context) Storage {
	parts, err := disk.PartitionsWithContext(ctx, false)
	s := Storage{At: time.Now().UTC(), Partial: err != nil, Volumes: []Volume{}}
	seen := map[string]bool{}
	for _, part := range parts {
		if !localVolume(part) || seen[part.Device] {
			continue
		}
		seen[part.Device] = true
		v := Volume{Path: part.Mountpoint, Device: part.Device, Type: part.Fstype}
		if v.Capacity = Usage(ctx, part.Mountpoint); v.Capacity == nil {
			s.Partial = true
		}
		s.Volumes = append(s.Volumes, v)
	}
	return s
}

type diskCount struct{ read, write uint64 }

// DiskSampler turns the system's byte counters into rates between two samples.
type DiskSampler struct {
	at       time.Time
	previous map[string]diskCount
}

// Fill sets the rate of every volume the system counts.
func (d *DiskSampler) Fill(ctx context.Context, s *Storage) {
	counters, err := disk.IOCountersWithContext(ctx)
	if err != nil {
		d.previous = nil
		return
	}
	now := map[string]diskCount{}
	for name, c := range counters {
		now[name] = diskCount{c.ReadBytes, c.WriteBytes}
	}
	d.apply(s, now, time.Now())
}

func (d *DiskSampler) apply(s *Storage, now map[string]diskCount, at time.Time) {
	seconds := at.Sub(d.at).Seconds()
	for i := range s.Volumes {
		name := counterName(s.Volumes[i])
		current, ok := now[name]
		before, had := d.previous[name]
		// A counter that went down belongs to a disk that was swapped or reset.
		if ok && had && seconds > 0 && current.read >= before.read && current.write >= before.write {
			s.Volumes[i].IO = &DiskRate{float64(current.read-before.read) / seconds, float64(current.write-before.write) / seconds}
		}
	}
	d.at, d.previous = at, now
}
