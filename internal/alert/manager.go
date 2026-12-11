package alert

import (
	"bufio"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	keepHistory = 200
	maxFile     = 1 << 20
)

// Record is one line of the history: an event and whether it reached every channel.
type Record struct {
	Event
	Delivered int `json:"delivered"`
	Failed    int `json:"failed"`
}

type ChannelStatus struct {
	Label  string     `json:"label"`
	LastAt *time.Time `json:"lastAt"`
	OK     bool       `json:"ok"`
	Error  string     `json:"error,omitempty"`
}

type View struct {
	SchemaVersion int             `json:"schemaVersion"`
	Channels      []ChannelStatus `json:"channels"`
	Active        []Alert         `json:"active"`
	History       []Record        `json:"history"`
}

type Manager struct {
	Host     string
	Inputs   func(now time.Time) Inputs
	Client   *http.Client
	Interval time.Duration
	Sleep    func(context.Context, time.Duration)
	Now      func() time.Time

	engine   *Engine
	channels []Channel
	path     string

	mu      sync.Mutex
	status  []ChannelStatus
	history []Record
	size    int64
}

// NewManager reads the earlier history from dir ("" keeps it in memory only).
func NewManager(dir, host string, channels []Channel, inputs func(time.Time) Inputs) *Manager {
	m := &Manager{
		Host: host, Inputs: inputs, Interval: 5 * time.Second, // as often as the inventory is read
		Client: &http.Client{Timeout: 10 * time.Second},
		Sleep: func(ctx context.Context, d time.Duration) {
			select {
			case <-ctx.Done():
			case <-time.After(d):
			}
		},
		Now:    time.Now,
		engine: NewEngine(), channels: channels,
	}
	m.status = make([]ChannelStatus, len(channels))
	for i, c := range channels {
		m.status[i].Label = c.Label()
	}
	if dir == "" {
		return m
	}
	m.path = filepath.Join(dir, "alerts.jsonl")
	if f, err := os.Open(m.path); err == nil {
		defer f.Close()
		scan := bufio.NewScanner(f)
		scan.Buffer(make([]byte, 64<<10), 1<<20)
		for scan.Scan() {
			var r Record
			if json.Unmarshal(scan.Bytes(), &r) == nil {
				m.history = append(m.history, r)
			}
		}
		if info, err := f.Stat(); err == nil {
			m.size = info.Size()
		}
		if len(m.history) > keepHistory {
			m.history = m.history[len(m.history)-keepHistory:]
		}
	}
	return m
}

func (m *Manager) Run(ctx context.Context) {
	for ctx.Err() == nil {
		m.Tick(ctx)
		m.Sleep(ctx, m.Interval)
	}
}

// Tick evaluates once and tells every channel about what changed.
func (m *Manager) Tick(ctx context.Context) {
	in := m.Inputs(m.Now())
	m.mu.Lock()
	events := m.engine.Evaluate(in)
	m.mu.Unlock()
	for _, e := range events {
		delivered, failed := m.deliver(ctx, e)
		slog.Info("alert", "kind", e.Kind, "key", e.Key, "severity", e.Severity, "delivered", delivered, "failed", failed)
		m.record(Record{Event: e, Delivered: delivered, Failed: failed})
	}
}

// deliver tries each channel up to three times, with a growing pause.
func (m *Manager) deliver(ctx context.Context, e Event) (delivered, failed int) {
	for i, c := range m.channels {
		var err error
		for attempt := 0; attempt < 3; attempt++ {
			if err = c.Send(ctx, m.Client, m.Host, e); err == nil {
				break
			}
			m.Sleep(ctx, time.Duration(attempt*2+1)*time.Second)
		}
		m.mark(i, err)
		if err == nil {
			delivered++
		} else {
			failed++
			slog.Warn("alert delivery failed", "channel", c.Label(), "error", err)
		}
	}
	return
}

func (m *Manager) mark(i int, err error) {
	now := m.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.status[i].LastAt, m.status[i].OK, m.status[i].Error = &now, err == nil, ""
	if err != nil {
		m.status[i].Error = err.Error()
	}
}

func (m *Manager) record(r Record) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.history = append(m.history, r)
	if len(m.history) > keepHistory {
		m.history = m.history[len(m.history)-keepHistory:]
	}
	if m.path == "" {
		return
	}
	if err := m.write(r); err != nil {
		slog.Error("alert history write", "error", err)
	}
}

func (m *Manager) write(r Record) error {
	if m.size >= maxFile {
		if err := os.Rename(m.path, filepath.Join(filepath.Dir(m.path), "alerts.1.jsonl")); err != nil {
			return err
		}
		m.size = 0
	}
	line, err := json.Marshal(r)
	if err != nil {
		return err
	}
	// A first run has no data directory yet.
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(m.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := f.Write(append(line, '\n'))
	m.size += int64(n)
	return err
}

// TestResult says how one channel answered a test message.
type TestResult struct {
	Label string `json:"label"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// Test sends one message to every channel, so the administrator can see it arrive.
func (m *Manager) Test(ctx context.Context) []TestResult {
	e := Event{
		Alert: Alert{Key: "test", Severity: Info, Title: "这是一条测试消息", Detail: "收到它说明这个渠道配置正确。"},
		Kind:  "firing", At: m.Now(),
	}
	out := make([]TestResult, 0, len(m.channels))
	for i, c := range m.channels {
		err := c.Send(ctx, m.Client, m.Host, e)
		m.mark(i, err)
		r := TestResult{Label: c.Label(), OK: err == nil}
		if err != nil {
			r.Error = err.Error()
		}
		out = append(out, r)
	}
	return out
}

func (m *Manager) View() View {
	m.mu.Lock()
	defer m.mu.Unlock()
	history := make([]Record, len(m.history))
	for i, r := range m.history { // newest first
		history[len(m.history)-1-i] = r
	}
	return View{
		SchemaVersion: 1,
		Channels:      append([]ChannelStatus(nil), m.status...),
		Active:        m.engine.Active(),
		History:       history,
	}
}
