package host

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// drmRoot is where the kernel lists graphics devices; tests point it at a scratch tree.
var drmRoot = "/sys/class/drm"

// amdGPUs reads the amdgpu driver's memory counters. Only cards with memory of their own report
// mem_info_vram_vendor; an APU's carve-out from the RAM does not, so it is skipped.
func amdGPUs() []GPU {
	cards, _ := filepath.Glob(filepath.Join(drmRoot, "card[0-9]*"))
	var list []GPU
	for _, card := range cards {
		dev := filepath.Join(card, "device")
		if strings.Contains(filepath.Base(card), "-") || !exists(filepath.Join(dev, "mem_info_vram_vendor")) {
			continue
		}
		total, ok1 := readUint(filepath.Join(dev, "mem_info_vram_total"))
		used, ok2 := readUint(filepath.Join(dev, "mem_info_vram_used"))
		if !ok1 || !ok2 || total == 0 {
			continue
		}
		g := GPU{ID: filepath.Base(card), Name: amdName(dev), Vendor: "amd", MemoryUsed: used, MemoryTotal: total}
		if busy, ok := readUint(filepath.Join(dev, "gpu_busy_percent")); ok {
			v := float64(busy)
			g.Load = &v
		}
		if temps, _ := filepath.Glob(filepath.Join(dev, "hwmon", "hwmon*", "temp1_input")); len(temps) > 0 {
			if milli, ok := readUint(temps[0]); ok {
				v := float64(milli) / 1000
				g.Temperature = &v
			}
		}
		if watts, _ := filepath.Glob(filepath.Join(dev, "hwmon", "hwmon*", "power1_average")); len(watts) > 0 {
			if micro, ok := readUint(watts[0]); ok {
				v := float64(micro) / 1e6
				g.Power = &v
			}
		}
		list = append(list, g)
	}
	return list
}

// amdName is the marketing name when the kernel knows it, else the PCI address.
func amdName(dev string) string {
	if b, err := os.ReadFile(filepath.Join(dev, "product_name")); err == nil && strings.TrimSpace(string(b)) != "" {
		return strings.TrimSpace(string(b))
	}
	if link, err := os.Readlink(dev); err == nil {
		return "AMD GPU " + filepath.Base(link)
	}
	return "AMD GPU"
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func readUint(path string) (uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return v, err == nil
}
