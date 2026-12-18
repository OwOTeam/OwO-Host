package host

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GPU is one dedicated graphics card: its own memory and, where the driver tells, load,
// temperature and power. Integrated graphics are left out: their "memory" is a slice of the RAM.
type GPU struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Vendor      string   `json:"vendor"` // nvidia or amd
	MemoryUsed  uint64   `json:"memoryUsed"`
	MemoryTotal uint64   `json:"memoryTotal"`
	Load        *float64 `json:"load"`        // percent
	Temperature *float64 `json:"temperature"` // °C
	Power       *float64 `json:"power"`       // watts
}

// nvidiaQuery asks nvidia-smi for the fields of GPU, one card per line.
var nvidiaQuery = []string{"--query-gpu=uuid,name,memory.used,memory.total,utilization.gpu,temperature.gpu,power.draw", "--format=csv,noheader,nounits"}

// parseNvidia reads nvidia-smi's CSV; memory is in MiB, and "[N/A]" marks what a card cannot tell.
func parseNvidia(out string) []GPU {
	var list []GPU
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(line, ",")
		if len(f) != 7 {
			continue
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		used, err1 := strconv.ParseUint(f[2], 10, 64)
		total, err2 := strconv.ParseUint(f[3], 10, 64)
		if err1 != nil || err2 != nil || total == 0 {
			continue
		}
		list = append(list, GPU{ID: f[0], Name: f[1], Vendor: "nvidia", MemoryUsed: used << 20, MemoryTotal: total << 20,
			Load: number(f[4]), Temperature: number(f[5]), Power: number(f[6])})
	}
	return list
}

func number(s string) *float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}

// gpuReader remembers whether nvidia-smi exists, so a host without it does not look every time.
type gpuReader struct {
	once   sync.Once
	nvidia string
}

func (g *gpuReader) read(ctx context.Context) []GPU {
	g.once.Do(func() { g.nvidia, _ = exec.LookPath("nvidia-smi") })
	list := amdGPUs()
	if g.nvidia == "" {
		return list
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, g.nvidia, nvidiaQuery...).Output()
	if err != nil {
		return list
	}
	return append(parseNvidia(string(out)), list...)
}
