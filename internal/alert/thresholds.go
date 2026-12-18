package alert

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
)

const (
	thresholdsSchema = 1
	maxDurationSec   = 3600
	defaultDuration  = 30
)

// Rule defines one threshold alert rule. Enabled false turns the check off.
// Duration is how many seconds the reading must stay at or above Value before firing.
type Rule struct {
	Enabled  bool     `json:"enabled"`
	Value    float64  `json:"value"`
	Duration int      `json:"duration"`
	Severity Severity `json:"severity,omitempty"`
}

func (r Rule) severity() Severity {
	if r.Severity == Critical {
		return Critical
	}
	return Warning
}

func (r Rule) validate(name string, percent bool) error {
	if r.Severity != "" && r.Severity != Warning && r.Severity != Critical {
		return fmt.Errorf("%s: invalid severity %q", name, r.Severity)
	}
	if r.Duration < 0 || r.Duration > maxDurationSec {
		return fmt.Errorf("%s: duration must be between 0 and %d", name, maxDurationSec)
	}
	if math.IsNaN(r.Value) || math.IsInf(r.Value, 0) {
		return fmt.Errorf("%s: value must be a finite number", name)
	}
	if !r.Enabled {
		if r.Value < 0 {
			return fmt.Errorf("%s: value cannot be negative", name)
		}
		return nil
	}
	if percent {
		if r.Value < 1 || r.Value > 100 {
			return fmt.Errorf("%s: value must be between 1 and 100", name)
		}
		return nil
	}
	if r.Value <= 0 {
		return fmt.Errorf("%s: value must be greater than 0", name)
	}
	return nil
}

// HostThresholds holds the host's performance alert rules.
// CPU, Memory and Disk are percentages (1..100); NetUp and NetDown are MiB/s on the busiest active non-loopback interface.
type HostThresholds struct {
	CPU     Rule `json:"cpu"`
	Memory  Rule `json:"memory"`
	Disk    Rule `json:"disk"`
	NetUp   Rule `json:"netUp"`
	NetDown Rule `json:"netDown"`
}

// VMThresholds holds one VM's performance alert rules.
// CPU and Memory are percentages (1..100); Disk is total file space on the host in GiB;
// NetUp and NetDown are packets/s reported by the host virtual switch.
type VMThresholds struct {
	CPU     Rule `json:"cpu"`
	Memory  Rule `json:"memory"`
	Disk    Rule `json:"disk"`
	NetUp   Rule `json:"netUp"`
	NetDown Rule `json:"netDown"`
}

// Thresholds is the full configurable alert threshold document stored in thresholds.json.
type Thresholds struct {
	SchemaVersion int                     `json:"schemaVersion"`
	Host          HostThresholds          `json:"host"`
	VMs           map[string]VMThresholds `json:"vms,omitempty"`
}

// DefaultThresholds preserves the historical 90% host disk warning while leaving new metrics off
// so upgrading panels do not send unexpected alerts.
func DefaultThresholds() Thresholds {
	return Thresholds{
		SchemaVersion: thresholdsSchema,
		Host: HostThresholds{
			CPU:     Rule{Enabled: false, Value: 90, Duration: defaultDuration, Severity: Warning},
			Memory:  Rule{Enabled: false, Value: 90, Duration: defaultDuration, Severity: Warning},
			Disk:    Rule{Enabled: true, Value: diskFire, Duration: 0, Severity: Warning},
			NetUp:   Rule{Enabled: false, Value: 50, Duration: defaultDuration, Severity: Warning},
			NetDown: Rule{Enabled: false, Value: 50, Duration: defaultDuration, Severity: Warning},
		},
		VMs: map[string]VMThresholds{},
	}
}

func (t Thresholds) normalized() Thresholds {
	if t.SchemaVersion == 0 {
		t.SchemaVersion = thresholdsSchema
	}
	norm := func(r Rule) Rule {
		if r.Severity == "" {
			r.Severity = Warning
		}
		return r
	}
	t.Host.CPU = norm(t.Host.CPU)
	t.Host.Memory = norm(t.Host.Memory)
	t.Host.Disk = norm(t.Host.Disk)
	t.Host.NetUp = norm(t.Host.NetUp)
	t.Host.NetDown = norm(t.Host.NetDown)
	if t.VMs == nil {
		t.VMs = map[string]VMThresholds{}
	} else {
		vms := make(map[string]VMThresholds, len(t.VMs))
		for id, v := range t.VMs {
			v.CPU = norm(v.CPU)
			v.Memory = norm(v.Memory)
			v.Disk = norm(v.Disk)
			v.NetUp = norm(v.NetUp)
			v.NetDown = norm(v.NetDown)
			vms[id] = v
		}
		t.VMs = vms
	}
	return t
}

func (t Thresholds) clone() Thresholds {
	out := t.normalized()
	vms := make(map[string]VMThresholds, len(out.VMs))
	for id, v := range out.VMs {
		vms[id] = v
	}
	out.VMs = vms
	return out
}

// Validate checks every host and VM rule for valid bounds and severity.
func (t Thresholds) Validate() error {
	if t.SchemaVersion != 0 && t.SchemaVersion != thresholdsSchema {
		return fmt.Errorf("unsupported schemaVersion %d", t.SchemaVersion)
	}
	checks := []struct {
		name    string
		rule    Rule
		percent bool
	}{
		{"host.cpu", t.Host.CPU, true},
		{"host.memory", t.Host.Memory, true},
		{"host.disk", t.Host.Disk, true},
		{"host.netUp", t.Host.NetUp, false},
		{"host.netDown", t.Host.NetDown, false},
	}
	for _, c := range checks {
		if err := c.rule.validate(c.name, c.percent); err != nil {
			return err
		}
	}
	for id, v := range t.VMs {
		if id == "" {
			return fmt.Errorf("vm id cannot be empty")
		}
		vmChecks := []struct {
			name    string
			rule    Rule
			percent bool
		}{
			{"vm." + id + ".cpu", v.CPU, true},
			{"vm." + id + ".memory", v.Memory, true},
			{"vm." + id + ".disk", v.Disk, false},
			{"vm." + id + ".netUp", v.NetUp, false},
			{"vm." + id + ".netDown", v.NetDown, false},
		}
		for _, c := range vmChecks {
			if err := c.rule.validate(c.name, c.percent); err != nil {
				return err
			}
		}
	}
	return nil
}

// ThresholdStore keeps Thresholds in thresholds.json in the data directory.
type ThresholdStore struct {
	path string
	mu   sync.Mutex
	cur  Thresholds
}

// OpenThresholds reads thresholds.json from dir ("" keeps defaults in memory).
// A damaged file returns an error so the caller can set it aside cleanly.
func OpenThresholds(dir string) (*ThresholdStore, error) {
	s := &ThresholdStore{cur: DefaultThresholds()}
	if dir == "" {
		return s, nil
	}
	s.path = filepath.Join(dir, "thresholds.json")
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var parsed Thresholds
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("thresholds.json is damaged: %w", err)
	}
	if err := parsed.Validate(); err != nil {
		return nil, fmt.Errorf("thresholds.json is invalid: %w", err)
	}
	s.cur = parsed.normalized()
	return s, nil
}

func (s *ThresholdStore) Get() Thresholds {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur.clone()
}

// Save validates and atomically writes the next thresholds to disk.
func (s *ThresholdStore) Save(next Thresholds) error {
	if err := next.Validate(); err != nil {
		return err
	}
	norm := next.normalized()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		raw, err := json.MarshalIndent(norm, "", "  ")
		if err != nil {
			return err
		}
		tmp := s.path + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o600); err != nil {
			return err
		}
		if err := os.Rename(tmp, s.path); err != nil {
			return err
		}
	}
	s.cur = norm.clone()
	return nil
}
