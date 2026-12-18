package alert

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func ptrF(v float64) *float64 { return &v }
func ptrU(v uint64) *uint64   { return &v }

func TestThresholdStoreAndValidation(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenThresholds(dir)
	if err != nil {
		t.Fatalf("open missing thresholds: %v", err)
	}
	def := store.Get()
	if !def.Host.Disk.Enabled || def.Host.Disk.Value != diskFire {
		t.Fatalf("expected default host disk rule enabled at %.1f%%, got %+v", diskFire, def.Host.Disk)
	}
	if def.Host.CPU.Enabled || def.Host.Memory.Enabled || def.Host.NetUp.Enabled || def.Host.NetDown.Enabled {
		t.Fatalf("expected non-disk host rules disabled by default: %+v", def.Host)
	}

	next := def
	next.Host.CPU = Rule{Enabled: true, Value: 85, Duration: 20, Severity: Critical}
	next.VMs["vm-1"] = VMThresholds{
		CPU: Rule{Enabled: true, Value: 80, Duration: 10, Severity: Warning},
	}
	if err := store.Save(next); err != nil {
		t.Fatalf("save valid thresholds: %v", err)
	}

	reloaded, err := OpenThresholds(dir)
	if err != nil {
		t.Fatalf("reopen thresholds: %v", err)
	}
	got := reloaded.Get()
	if !got.Host.CPU.Enabled || got.Host.CPU.Value != 85 || got.Host.CPU.Severity != Critical {
		t.Fatalf("unexpected reloaded host CPU rule: %+v", got.Host.CPU)
	}
	if !got.VMs["vm-1"].CPU.Enabled || got.VMs["vm-1"].CPU.Value != 80 {
		t.Fatalf("unexpected reloaded vm-1 CPU rule: %+v", got.VMs["vm-1"].CPU)
	}

	// Reject out-of-range percentage
	bad := next
	bad.Host.CPU.Value = 150
	if err := store.Save(bad); err == nil {
		t.Fatalf("expected validation error for CPU > 100")
	}

	// Reject damaged JSON on open
	if err := os.WriteFile(filepath.Join(dir, "thresholds.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenThresholds(dir); err == nil {
		t.Fatalf("expected error on damaged thresholds.json")
	}
}

func TestEngineHostMetricDurationAndHysteresis(t *testing.T) {
	eng := NewEngine()
	th := DefaultThresholds()
	th.Host.CPU = Rule{Enabled: true, Value: 80, Duration: 30, Severity: Critical}
	th.Host.NetUp = Rule{Enabled: true, Value: 10, Duration: 0, Severity: Warning}
	base := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	// First crossing starts duration tracking, does not fire yet.
	ev := eng.Evaluate(Inputs{
		Now:        base,
		Thresholds: th,
		HostCPU:    ptrF(85),
		HostNetUp:  &NetReading{Interface: "eth0", BytesPerS: 12 * 1024 * 1024},
	})
	if len(ev) != 1 || ev[0].Key != "host:netUp" || ev[0].Kind != "firing" {
		t.Fatalf("expected only immediate netUp firing, got %+v", ev)
	}

	// After 20s still under 30s duration.
	ev = eng.Evaluate(Inputs{
		Now:        base.Add(20 * time.Second),
		Thresholds: th,
		HostCPU:    ptrF(85),
		HostNetUp:  &NetReading{Interface: "eth0", BytesPerS: 9.5 * 1024 * 1024}, // inside hysteresis band (9.5 >= 9.0)
	})
	if len(ev) != 0 {
		t.Fatalf("expected no events during duration/hysteresis, got %+v", ev)
	}

	// After 31s CPU fires; netUp drops below 9.0 MiB/s and resolves.
	ev = eng.Evaluate(Inputs{
		Now:        base.Add(31 * time.Second),
		Thresholds: th,
		HostCPU:    ptrF(85),
		HostNetUp:  &NetReading{Interface: "eth0", BytesPerS: 8 * 1024 * 1024},
	})
	if len(ev) != 2 {
		t.Fatalf("expected 2 events (cpu fire + netUp resolve), got %+v", ev)
	}
	foundCPU, foundNet := false, false
	for _, e := range ev {
		if e.Key == "host:cpu" && e.Kind == "firing" && e.Severity == Critical {
			foundCPU = true
		}
		if e.Key == "host:netUp" && e.Kind == "resolved" {
			foundNet = true
		}
	}
	if !foundCPU || !foundNet {
		t.Fatalf("unexpected events: %+v", ev)
	}

	// Disabling CPU rule resolves active alert immediately.
	th.Host.CPU.Enabled = false
	ev = eng.Evaluate(Inputs{
		Now:        base.Add(40 * time.Second),
		Thresholds: th,
		HostCPU:    ptrF(95),
	})
	if len(ev) != 1 || ev[0].Key != "host:cpu" || ev[0].Kind != "resolved" {
		t.Fatalf("expected cpu resolve on disable, got %+v", ev)
	}
}

func TestEngineVMMetricAlerts(t *testing.T) {
	eng := NewEngine()
	th := DefaultThresholds()
	th.VMs["vm-a"] = VMThresholds{
		CPU:     Rule{Enabled: true, Value: 75, Duration: 0, Severity: Warning},
		Memory:  Rule{Enabled: true, Value: 80, Duration: 0, Severity: Warning},
		Disk:    Rule{Enabled: true, Value: 50, Duration: 0, Severity: Critical},
		NetDown: Rule{Enabled: true, Value: 1000, Duration: 0, Severity: Warning},
	}
	base := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	ev := eng.Evaluate(Inputs{
		Now:        base,
		Thresholds: th,
		VMUsage: []VMReading{{
			ID: "vm-a", Name: "web", Running: true,
			CPU: ptrF(80), MemoryPercent: ptrF(85),
			DiskBytes: ptrU(60 << 30),
			NetDown:   ptrF(1500),
		}},
	})
	if len(ev) != 4 {
		t.Fatalf("expected 4 firing VM alerts, got %d: %+v", len(ev), ev)
	}

	// Stopping the VM resolves runtime metrics (CPU/Mem/Net) but keeps disk alert firing.
	ev = eng.Evaluate(Inputs{
		Now:        base.Add(10 * time.Second),
		Thresholds: th,
		VMUsage: []VMReading{{
			ID: "vm-a", Name: "web", Running: false,
			DiskBytes: ptrU(60 << 30),
		}},
	})
	if len(ev) != 3 {
		t.Fatalf("expected 3 resolved runtime alerts when stopped, got %d: %+v", len(ev), ev)
	}
	active := eng.Active()
	if len(active) != 1 || active[0].Key != "vm-metric:vm-a:disk" {
		t.Fatalf("expected only disk alert remaining active, got %+v", active)
	}
}
