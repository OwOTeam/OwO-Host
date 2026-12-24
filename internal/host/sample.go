package host

import (
	"context"
	"math"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"owohost/internal/netcfg"

	"github.com/shirou/gopsutil/v4/cpu"
	system "github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	traffic "github.com/shirou/gopsutil/v4/net"
)

// Identity is the host as the overview names it. System is the release, such as "Ubuntu 24.04.1
// LTS"; it is empty when the system does not say, and the page falls back to OS.
type Identity struct {
	Name   string `json:"name"`
	OS     string `json:"os"`
	System string `json:"system"`
	Kernel string `json:"kernel"`
	Arch   string `json:"arch"`
	Cores  int    `json:"cores"`
	Boot   uint64 `json:"boot"`
}

func Identify(ctx context.Context) Identity {
	name, _ := os.Hostname()
	boot, _ := system.BootTimeWithContext(ctx)
	release, kernel := release(ctx)
	return Identity{name, runtime.GOOS, release, kernel, runtime.GOARCH, runtime.NumCPU(), boot}
}

type Memory struct {
	Total     uint64 `json:"total"`
	Available uint64 `json:"available"`
}
type Rate struct {
	Rx float64 `json:"rx"`
	Tx float64 `json:"tx"`
}
type Interface struct {
	Name      string   `json:"name"`
	Up        bool     `json:"up"`
	Loopback  bool     `json:"loopback"`
	Virtual   bool     `json:"virtual"` // not a network card: VMware, Docker, VPNs, bridges
	Addresses []string `json:"addresses"`
}
type Point struct {
	At     time.Time       `json:"at"`
	CPU    *float64        `json:"cpu"`
	Memory *Memory         `json:"memory"`
	Rates  map[string]Rate `json:"rates"`
	GPUs   []GPU           `json:"gpus,omitempty"` // dedicated graphics cards only
}
type baseline struct {
	at     time.Time
	rx, tx uint64
}

func (b baseline) rate(prev baseline) *Rate {
	seconds := b.at.Sub(prev.at).Seconds()
	if prev.at.IsZero() || seconds <= 0 || b.rx < prev.rx || b.tx < prev.tx {
		return nil
	}
	return &Rate{float64(b.rx-prev.rx) / seconds, float64(b.tx-prev.tx) / seconds}
}

type Sampler struct {
	cpuReady bool
	previous map[int]baseline
	gpus     gpuReader
}

func (s *Sampler) Read(ctx context.Context) (Point, []Interface) {
	p := Point{At: time.Now().UTC(), Rates: map[string]Rate{}}
	usage, err := cpu.PercentWithContext(ctx, 0, false)
	if err == nil && len(usage) > 0 && s.cpuReady {
		v := math.Max(0, math.Min(100, usage[0]))
		p.CPU = &v
	}
	s.cpuReady = err == nil
	if m, e := mem.VirtualMemoryWithContext(ctx); e == nil {
		p.Memory = &Memory{m.Total, m.Available}
	}
	p.GPUs = s.gpus.read(ctx)
	links, err := net.Interfaces()
	if err != nil {
		s.previous = nil
		return p, nil
	}
	counters, _ := traffic.IOCountersWithContext(ctx, true)
	byName := make(map[string]traffic.IOCountersStat, len(counters))
	for _, c := range counters {
		byName[c.Name] = c
	}
	next := make(map[int]baseline)
	interfaces := make([]Interface, 0, len(links))
	now := time.Now()
	for _, link := range links {
		item := Interface{Name: link.Name, Up: link.Flags&net.FlagRunning != 0, Loopback: link.Flags&net.FlagLoopback != 0, Virtual: netcfg.Virtual(link.Name)}
		addrs, _ := link.Addrs()
		for _, addr := range addrs {
			item.Addresses = append(item.Addresses, addr.String())
		}
		interfaces = append(interfaces, item)
		if c, ok := byName[link.Name]; ok && item.Up {
			current := baseline{now, c.BytesRecv, c.BytesSent}
			next[link.Index] = current
			if rate := current.rate(s.previous[link.Index]); rate != nil {
				p.Rates[link.Name] = *rate
			}
		}
	}
	s.previous = next
	slices.SortFunc(interfaces, func(a, b Interface) int { return strings.Compare(a.Name, b.Name) })
	return p, interfaces
}
