package rgb

import (
	"context"
	"log/slog"
	"maps"
	"slices"

	"owohost/internal/openrgb"
)

// AlertLight turns every light to one colour while an alert of at least Level is active, and back
// when it ends.
type AlertLight struct {
	Enabled bool   `json:"enabled"`
	Color   string `json:"color"`
	Level   string `json:"level"` // "critical", or "warning" for warnings and worse
}

// AlertView is the setting and whether the lights show an alert now.
type AlertView struct {
	AlertLight
	Showing bool `json:"showing"`
}

// snapshot is what a device showed before the alert colour.
type snapshot struct {
	mode   int
	m      openrgb.Mode
	colors []openrgb.Color
}

func (a AlertLight) valid() bool {
	return hexColor.MatchString(a.Color) && (a.Level == "critical" || a.Level == "warning")
}

func (m *Manager) Alert() AlertView {
	m.mu.Lock()
	a := m.alert
	m.mu.Unlock()
	m.alertMu.Lock() // showing is guarded by alertMu; never take mu while holding it first elsewhere
	defer m.alertMu.Unlock()
	return AlertView{AlertLight: a, Showing: m.showing != nil}
}

// SetAlert saves the alert light. Turning it off puts the lights back at once.
func (m *Manager) SetAlert(ctx context.Context, a AlertLight) string {
	if !a.valid() {
		return CodeInvalid
	}
	m.mu.Lock()
	m.alert = a
	err := m.save()
	m.mu.Unlock()
	if err != nil {
		slog.Error("rgb settings save", "error", err)
		return CodeSaveFailed
	}
	if !a.Enabled {
		m.Alerts(ctx, "")
	}
	return ""
}

// Alerts tells the lights the worst active severity ("" when nothing is active).
func (m *Manager) Alerts(ctx context.Context, worst string) {
	m.mu.Lock()
	a := m.alert
	m.mu.Unlock()
	want := a.Enabled && (worst == "critical" || worst == "warning" && a.Level == "warning")
	m.alertMu.Lock()
	defer m.alertMu.Unlock()
	if want == (m.showing != nil) {
		return
	}
	code := m.session(ctx, func(c *openrgb.Client, devices []openrgb.Device) string {
		if want {
			m.showing = map[string]snapshot{}
			for _, d := range devices {
				if d.ActiveMode >= 0 && d.ActiveMode < len(d.Modes) {
					m.showing[key(d)] = snapshot{d.ActiveMode, d.Modes[d.ActiveMode], slices.Clone(d.Colors)}
				}
				if code := applyColor(c, d, parseColor(a.Color)); code != "" {
					slog.Warn("rgb alert colour", "device", d.Name, "error", code)
				}
			}
			return ""
		}
		m.mu.Lock()
		saved := maps.Clone(m.saved)
		m.mu.Unlock()
		for _, d := range devices {
			if s, ok := saved[key(d)]; ok {
				apply(c, d, s)
			} else if before, ok := m.showing[key(d)]; ok {
				restore(c, d, before)
			}
		}
		m.showing = nil
		return ""
	})
	if code != "" {
		slog.Warn("rgb alert", "error", code)
	}
}

func restore(c *openrgb.Client, d openrgb.Device, s snapshot) {
	err := c.SetMode(d.Index, s.mode, s.m)
	if err == nil && s.m.ColorMode == openrgb.ModeColorsPerLED && len(s.colors) == len(d.Colors) {
		err = c.SetLEDs(d.Index, s.colors)
	}
	if err != nil {
		slog.Warn("rgb restore after alert", "device", d.Name, "error", err)
	}
}
