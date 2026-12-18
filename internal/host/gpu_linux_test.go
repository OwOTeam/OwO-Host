package host

import (
	"os"
	"path/filepath"
	"testing"
)

// A discrete Radeon is listed; an APU's carve-out (no mem_info_vram_vendor) and connectors are not.
func TestAMDDiscreteOnly(t *testing.T) {
	root := t.TempDir()
	write := func(path, value string) {
		os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755)
		os.WriteFile(filepath.Join(root, path), []byte(value+"\n"), 0o644)
	}
	write("card0/device/mem_info_vram_total", "536870912")
	write("card0/device/mem_info_vram_used", "17502208")
	write("card1/device/mem_info_vram_vendor", "samsung")
	write("card1/device/mem_info_vram_total", "8573157376")
	write("card1/device/mem_info_vram_used", "1073741824")
	write("card1/device/gpu_busy_percent", "37")
	write("card1/device/product_name", "Radeon RX 6600")
	write("card1/device/hwmon/hwmon3/temp1_input", "54000")
	write("card1/device/hwmon/hwmon3/power1_average", "12500000")
	write("card1-DP-1/device/mem_info_vram_vendor", "samsung")
	old := drmRoot
	drmRoot = root
	defer func() { drmRoot = old }()
	list := amdGPUs()
	if len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	g := list[0]
	if g.Name != "Radeon RX 6600" || g.MemoryUsed != 1<<30 || *g.Load != 37 || *g.Temperature != 54 || *g.Power != 12.5 {
		t.Fatalf("%+v", g)
	}
}
