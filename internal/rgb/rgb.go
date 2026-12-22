// Package rgb manages the host's RGB lighting through an OpenRGB server (experimental). It keeps
// the last setting of each device and applies it again when the panel starts, because most lights
// forget their setting when the power goes.
package rgb

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"owohost/internal/openrgb"
)

// Error codes the API returns.
const (
	CodeUnavailable = "rgbUnavailable" // no OpenRGB server answers
	CodeNotFound    = "notFound"
	CodeInvalid     = "invalid"
	CodeUnsupported = "rgbUnsupported" // the device has no mode that can show one colour
	CodeFailed      = "rgbFailed"
	CodeSaveFailed  = "saveFailed"
)

// Tested lists the devices tried on real hardware. Others OpenRGB detects work in principle.
var Tested = []string{"Corsair Vengeance RGB Pro DDR4"}

// Setting is what the user chose for one device.
type Setting struct {
	Action string `json:"action"` // off, color or mode
	Color  string `json:"color,omitempty"`
	Mode   string `json:"mode,omitempty"`
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (s Setting) valid() bool {
	switch s.Action {
	case "off":
		return true
	case "color":
		return hexColor.MatchString(s.Color)
	case "mode":
		return s.Mode != ""
	}
	return false
}

type Zone struct {
	Name   string `json:"name"`
	LEDs   int    `json:"leds"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	// Matrix holds, row by row, the index of the LED within the zone, or -1 for a gap.
	Matrix []int `json:"matrix,omitempty"`
}

type Device struct {
	ID       int      `json:"id"`
	Name     string   `json:"name"`
	Vendor   string   `json:"vendor"`
	Type     string   `json:"type"`
	Location string   `json:"location"`
	Modes    []string `json:"modes"`
	Mode     string   `json:"mode"`
	Zones    []Zone   `json:"zones"`
	Colors   []string `json:"colors"`
	Tested   bool     `json:"tested"`
	Saved    *Setting `json:"saved"`
}

var types = []string{"motherboard", "dram", "gpu", "cooler", "ledstrip", "keyboard", "mouse", "mousemat", "headset",
	"headsetStand", "gamepad", "light", "speaker", "virtual", "storage", "case", "microphone", "accessory", "keypad"}

type Manager struct {
	address string
	file    string
	mu      sync.Mutex
	saved   map[string]Setting
	alert   AlertLight

	alertMu sync.Mutex // one alert change at a time
	showing map[string]snapshot
}

// stored is rgb.json.
type stored struct {
	Devices map[string]Setting `json:"devices"`
	Alert   AlertLight         `json:"alert"`
}

// Open reads the saved settings from dir/rgb.json.
func Open(address, dir string) (*Manager, error) {
	m := &Manager{address: address, file: filepath.Join(dir, "rgb.json"), saved: map[string]Setting{}}
	data, err := os.ReadFile(m.file)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	var s stored
	if err == nil {
		err = json.Unmarshal(data, &s)
	}
	if s.Devices != nil {
		m.saved = s.Devices
	}
	m.alert = s.Alert
	return m, err
}

func key(d openrgb.Device) string { return d.Name + "|" + d.Location }

func (m *Manager) session(ctx context.Context, work func(*openrgb.Client, []openrgb.Device) string) string {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c, err := openrgb.Dial(ctx, m.address)
	if err != nil {
		return CodeUnavailable
	}
	defer c.Close()
	devices, err := c.Devices()
	if err != nil {
		slog.Warn("openrgb devices", "error", err)
		return CodeFailed
	}
	return work(c, devices)
}

// List returns the devices, or CodeUnavailable when no OpenRGB server answers.
func (m *Manager) List(ctx context.Context) ([]Device, string) {
	var out []Device
	code := m.session(ctx, func(_ *openrgb.Client, devices []openrgb.Device) string {
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, d := range devices {
			out = append(out, m.view(d))
		}
		return ""
	})
	return out, code
}

func (m *Manager) view(d openrgb.Device) Device {
	v := Device{ID: d.Index, Name: d.Name, Vendor: d.Vendor, Type: "unknown", Location: d.Location,
		Tested: slices.Contains(Tested, d.Name), Modes: []string{}, Zones: []Zone{}, Colors: []string{}}
	if d.Type >= 0 && int(d.Type) < len(types) {
		v.Type = types[d.Type]
	}
	for _, mode := range d.Modes {
		v.Modes = append(v.Modes, mode.Name)
	}
	if d.ActiveMode >= 0 && d.ActiveMode < len(d.Modes) {
		v.Mode = d.Modes[d.ActiveMode].Name
	}
	for _, z := range d.Zones {
		zone := Zone{Name: z.Name, LEDs: int(z.LEDsCount), Width: int(z.Width), Height: int(z.Height)}
		for _, i := range z.Matrix {
			if i == 0xFFFFFFFF {
				zone.Matrix = append(zone.Matrix, -1)
			} else {
				zone.Matrix = append(zone.Matrix, int(i))
			}
		}
		v.Zones = append(v.Zones, zone)
	}
	for _, c := range d.Colors {
		v.Colors = append(v.Colors, c.Hex())
	}
	if s, ok := m.saved[key(d)]; ok {
		v.Saved = &s
	}
	return v
}

// Apply sets device id and remembers the setting. It returns the device's name for the journal.
func (m *Manager) Apply(ctx context.Context, id int, s Setting) (string, string) {
	if !s.valid() {
		return "", CodeInvalid
	}
	var name string
	code := m.session(ctx, func(c *openrgb.Client, devices []openrgb.Device) string {
		if id < 0 || id >= len(devices) {
			return CodeNotFound
		}
		d := devices[id]
		name = d.Name
		if code := apply(c, d, s); code != "" {
			return code
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		m.saved[key(d)] = s
		if err := m.save(); err != nil {
			slog.Error("rgb settings save", "error", err)
			return CodeSaveFailed
		}
		return ""
	})
	return name, code
}

func (m *Manager) save() error {
	data, err := json.MarshalIndent(stored{Devices: m.saved, Alert: m.alert}, "", "  ")
	if err != nil {
		return err
	}
	temp := m.file + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, m.file)
}

// Restore applies the saved settings once an OpenRGB server answers, trying every interval for a
// while: after a cold start the server and the lights may come up after the panel.
func (m *Manager) Restore(ctx context.Context, interval time.Duration, attempts int) {
	m.mu.Lock()
	pending := len(m.saved)
	m.mu.Unlock()
	if pending == 0 {
		return
	}
	for range attempts {
		code := m.session(ctx, func(c *openrgb.Client, devices []openrgb.Device) string {
			m.mu.Lock()
			defer m.mu.Unlock()
			found := 0
			for _, d := range devices {
				if s, ok := m.saved[key(d)]; ok {
					found++
					if code := apply(c, d, s); code != "" {
						slog.Warn("rgb restore", "device", d.Name, "error", code)
					}
				}
			}
			if found < len(m.saved) {
				return CodeNotFound
			}
			return ""
		})
		if code == "" {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
	slog.Warn("rgb restore gave up; some saved devices did not appear")
}

func modeIndex(d openrgb.Device, name string) int {
	return slices.IndexFunc(d.Modes, func(m openrgb.Mode) bool { return strings.EqualFold(m.Name, name) })
}

func apply(c *openrgb.Client, d openrgb.Device, s Setting) string {
	var err error
	switch s.Action {
	case "off":
		if i := modeIndex(d, "Off"); i >= 0 {
			err = c.SetMode(d.Index, i, d.Modes[i])
		} else {
			return applyColor(c, d, openrgb.Color{})
		}
	case "color":
		return applyColor(c, d, parseColor(s.Color))
	case "mode":
		i := modeIndex(d, s.Mode)
		if i < 0 {
			return CodeInvalid
		}
		err = c.SetMode(d.Index, i, d.Modes[i])
	}
	if err != nil {
		slog.Warn("openrgb set", "device", d.Name, "error", err)
		return CodeFailed
	}
	return ""
}

// applyColor prefers Static, which the device keeps by itself, over Direct.
func applyColor(c *openrgb.Client, d openrgb.Device, col openrgb.Color) string {
	var err error
	if i := modeIndex(d, "Static"); i >= 0 && d.Modes[i].ColorMode == openrgb.ModeColorsModeSpecific {
		m := d.Modes[i]
		m.Colors = slices.Repeat([]openrgb.Color{col}, max(len(m.Colors), int(min(m.ColorsMin, math.MaxUint16)), 1)) // OpenRGB counts them in 16 bits
		err = c.SetMode(d.Index, i, m)
	} else if i := modeIndex(d, "Direct"); i >= 0 && d.Modes[i].ColorMode == openrgb.ModeColorsPerLED {
		if err = c.SetMode(d.Index, i, d.Modes[i]); err == nil {
			err = c.SetLEDs(d.Index, slices.Repeat([]openrgb.Color{col}, len(d.Colors)))
		}
	} else {
		return CodeUnsupported
	}
	if err != nil {
		slog.Warn("openrgb set", "device", d.Name, "error", err)
		return CodeFailed
	}
	return ""
}

func parseColor(hex string) openrgb.Color {
	v, _ := strconv.ParseUint(hex[1:], 16, 32) // checked by Setting.valid
	return openrgb.Color{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v)}
}
