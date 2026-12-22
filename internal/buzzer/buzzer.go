// Package buzzer beeps the host's PC speaker when an alert starts (experimental). The panel keeps
// the setting; the privileged helper plays the tones.
package buzzer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"owohost/internal/alert"
)

type Note struct {
	Hz int `json:"hz"`
	Ms int `json:"ms"`
}

// Presets are the ready-made patterns; "custom" uses Settings.Notes.
var Presets = map[string][]Note{
	"triple": {{1000, 150}, {0, 100}, {1000, 150}, {0, 100}, {1000, 150}},
	"long":   {{880, 1500}},
	"rising": {{523, 180}, {659, 180}, {784, 180}, {1047, 360}},
	"sos": {{900, 120}, {0, 80}, {900, 120}, {0, 80}, {900, 120}, {0, 240},
		{900, 360}, {0, 80}, {900, 360}, {0, 80}, {900, 360}, {0, 240},
		{900, 120}, {0, 80}, {900, 120}, {0, 80}, {900, 120}},
}

type Settings struct {
	Enabled bool   `json:"enabled"`
	Level   string `json:"level"`   // "critical", or "warning" for warnings and worse
	Pattern string `json:"pattern"` // a preset name or "custom"
	Notes   []Note `json:"notes,omitempty"`
}

// ErrInvalid is a setting the panel cannot use; the helper checks the tones themselves again.
var ErrInvalid = errors.New("invalid buzzer setting")

func (s Settings) valid() bool {
	if s.Level != "critical" && s.Level != "warning" {
		return false
	}
	if s.Pattern == "custom" {
		return len(s.Notes) > 0 && len(s.Notes) <= 32
	}
	_, ok := Presets[s.Pattern]
	return ok
}

// Tune is what the setting plays.
func (s Settings) Tune() []Note {
	if s.Pattern == "custom" {
		return s.Notes
	}
	return Presets[s.Pattern]
}

const playLimit = 15 * time.Second

// Player plays notes; the panel's is the privileged helper.
type Player func(ctx context.Context, notes []Note) error

type Manager struct {
	file string
	play Player
	mu   sync.Mutex
	set  Settings
	seen map[string]bool // active alerts already announced
}

func Open(dir string, play Player) (*Manager, error) {
	m := &Manager{file: filepath.Join(dir, "buzzer.json"), play: play, set: Settings{Level: "critical", Pattern: "triple"}}
	data, err := os.ReadFile(m.file)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &m.set)
	}
	return m, err
}

func (m *Manager) Get() Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.set
}

func (m *Manager) Set(s Settings) error {
	if !s.valid() {
		return ErrInvalid
	}
	if s.Pattern != "custom" {
		s.Notes = nil
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	temp := m.file + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temp, m.file); err != nil {
		return err
	}
	m.set = s
	return nil
}

func (m *Manager) Play(ctx context.Context, notes []Note) error { return m.play(ctx, notes) }

// Alerts beeps once for each alert that is new since the last call and at least the chosen level.
func (m *Manager) Alerts(ctx context.Context, active []alert.Alert) {
	m.mu.Lock()
	s := m.set
	fresh := false
	seen := map[string]bool{}
	for _, a := range active {
		seen[a.Key] = true
		loud := a.Severity == alert.Critical || a.Severity == alert.Warning && s.Level == "warning"
		if loud && !m.seen[a.Key] {
			fresh = true
		}
	}
	m.seen = seen
	m.mu.Unlock()
	if fresh && s.Enabled {
		// The longest tune is a few seconds; a helper that hangs must not hold the alerts up.
		ctx, cancel := context.WithTimeout(ctx, playLimit)
		defer cancel()
		m.play(ctx, s.Tune())
	}
}
