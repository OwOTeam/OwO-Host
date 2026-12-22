package alert

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"os"
	"owohost/internal/i18n"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const (
	keepHistory = 200
	maxFile     = 1 << 20
	maxQueue    = 100 // events waiting for the channels
)

// Record is one line of the history: an event and how many channels it reached. An event that goes to
// channels is written twice, at once as pending and again when they have been tried.
type Record struct {
	Event
	Delivered int  `json:"delivered"`
	Failed    int  `json:"failed"`
	Pending   bool `json:"pending,omitempty"`
}

func (r Record) sameEvent(o Record) bool {
	return r.Key == o.Key && r.Kind == o.Kind && r.At.Equal(o.At)
}

type ChannelStatus struct {
	Label  string     `json:"label"`
	LastAt *time.Time `json:"lastAt"`
	OK     bool       `json:"ok"`
	Error  string     `json:"error,omitempty"`
	err    error      // the same failure, to word it for each reader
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

	// EmailTLS and EmailDial let tests reach a mail server of their own.
	EmailTLS  *tls.Config
	EmailDial func(ctx context.Context, address string) (net.Conn, error)

	engine   *Engine
	channels []Channel
	path     string
	queue    chan Event

	mu       sync.Mutex
	email    EmailSettings
	status   map[string]*ChannelStatus
	history  []Record
	size     int64
	lastTest time.Time
	watchers []func([]Alert)
}

// OnChange calls f with the active alerts after every evaluation that started or ended one, from
// the alert loop. Call it before Run.
func (m *Manager) OnChange(f func([]Alert)) { m.watchers = append(m.watchers, f) }

// sender is one way to reach the administrator.
type sender interface {
	ID() string // keeps the status of two channels with the same label apart
	Label() string
	Send(ctx context.Context, host string, e Event) error
}

// webhook adapts a Channel, which needs the manager's HTTP client.
type webhook struct {
	id     string
	c      Channel
	client func() *http.Client
}

func (w webhook) ID() string    { return w.id }
func (w webhook) Label() string { return w.c.Label() }
func (w webhook) Send(ctx context.Context, host string, e Event) error {
	return w.c.Send(ctx, w.client(), host, e)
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
		engine: NewEngine(), channels: channels, queue: make(chan Event, maxQueue),
	}
	m.status = map[string]*ChannelStatus{}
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
				m.keep(r)
			}
		}
		for i := range m.history {
			if m.history[i].Pending { // the panel stopped before the channels were through
				m.history[i].Pending, m.history[i].Failed = false, 1
			}
		}
		if info, err := f.Stat(); err == nil {
			m.size = info.Size()
		}
	}
	return m
}

func (m *Manager) Run(ctx context.Context) {
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case e := <-m.queue:
				m.deliver(ctx, e)
			}
		}
	}()
	for ctx.Err() == nil {
		m.Tick(ctx)
		m.Sleep(ctx, m.Interval)
	}
}

// Tick evaluates once. The watchers on this host, such as the lights and the buzzer, hear of a change
// at once; the channels get it from the queue, so one that does not answer holds nothing up.
func (m *Manager) Tick(ctx context.Context) {
	in := m.Inputs(m.Now())
	m.mu.Lock()
	events := m.engine.Evaluate(in)
	active := m.engine.Active()
	m.mu.Unlock()
	for _, e := range events {
		slog.Info("alert", "kind", e.Kind, "key", e.Key, "severity", e.Severity)
	}
	if len(events) > 0 {
		for _, f := range m.watchers {
			f(active)
		}
	}
	for _, e := range events {
		m.send(e)
	}
}

// send puts an event into the history and hands it to the channels, without waiting for them.
func (m *Manager) send(e Event) {
	n := len(m.senders())
	if n == 0 {
		m.record(Record{Event: e})
		return
	}
	m.record(Record{Event: e, Pending: true})
	select {
	case m.queue <- e:
	default:
		slog.Warn("alert not sent: too many are waiting for the channels", "key", e.Key)
		m.record(Record{Event: e, Failed: n})
	}
}

// senders lists every configured channel: the webhooks, then the mail server if one is set up.
func (m *Manager) senders() []sender {
	m.mu.Lock()
	email := m.email
	m.mu.Unlock()
	out := make([]sender, 0, len(m.channels)+1)
	for i, c := range m.channels {
		out = append(out, webhook{"webhook:" + strconv.Itoa(i), c, func() *http.Client { return m.Client }})
	}
	if email.Configured() {
		out = append(out, m.emailSender(email))
	}
	return out
}

func (m *Manager) emailSender(s EmailSettings) EmailSender {
	return EmailSender{S: s, TLS: m.EmailTLS, Dial: m.EmailDial, Now: m.Now}
}

// SetEmail changes the mail settings while the panel runs.
func (m *Manager) SetEmail(s EmailSettings) {
	m.mu.Lock()
	m.email = s
	m.mu.Unlock()
}

// deliver tries each channel up to three times, with a growing pause, and records how that went.
func (m *Manager) deliver(ctx context.Context, e Event) {
	delivered, failed := 0, 0
	for _, s := range m.senders() {
		var err error
		for attempt := 0; attempt < 3; attempt++ {
			if err = s.Send(ctx, m.Host, e); err == nil {
				break
			}
			m.Sleep(ctx, time.Duration(attempt*2+1)*time.Second)
		}
		m.mark(s, err)
		if err == nil {
			delivered++
		} else {
			failed++
			slog.Warn("alert delivery failed", "channel", s.Label(), "error", err)
		}
	}
	slog.Info("alert sent", "kind", e.Kind, "key", e.Key, "delivered", delivered, "failed", failed)
	m.record(Record{Event: e, Delivered: delivered, Failed: failed})
}

func (m *Manager) mark(s sender, err error) {
	now := m.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.status[s.ID()]
	if st == nil {
		st = &ChannelStatus{}
		m.status[s.ID()] = st
	}
	st.Label = s.Label()
	st.LastAt, st.OK, st.Error, st.err = &now, err == nil, "", err
	if err != nil {
		st.Error = err.Error()
	}
}

func (m *Manager) record(r Record) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.keep(r)
	if m.path == "" {
		return
	}
	if err := m.write(r); err != nil {
		slog.Error("alert history write", "error", err)
	}
}

// keep adds r to the history in memory, in place of the pending record of the same event.
func (m *Manager) keep(r Record) {
	for i := len(m.history) - 1; i >= 0 && !r.Pending; i-- {
		if m.history[i].Pending && m.history[i].sameEvent(r) {
			m.history[i] = r
			return
		}
	}
	m.history = append(m.history, r)
	if len(m.history) > keepHistory {
		m.history = m.history[len(m.history)-keepHistory:]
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
	err   error
}

// In words the failure in l.
func (r TestResult) In(l i18n.Lang) TestResult {
	if r.err != nil {
		r.Error = i18n.Localize(l, r.err)
	}
	return r
}

// Test sends one message to every channel, so the administrator can see it arrive.
func (m *Manager) Test(ctx context.Context) []TestResult {
	e := Event{
		Alert: NewAlert("test", Info, i18n.M("This is a test message"), i18n.M("Receiving it means this channel is set up correctly."), m.Now()),
		Kind:  "firing", At: m.Now(),
	}
	senders := m.senders()
	out := make([]TestResult, 0, len(senders))
	for _, s := range senders {
		err := s.Send(ctx, m.Host, e)
		m.mark(s, err)
		r := TestResult{Label: s.Label(), OK: err == nil, err: err}
		if err != nil {
			r.Error = err.Error()
		}
		out = append(out, r)
	}
	return out
}

// ErrTooSoon is returned when test mail is asked for again right away.
var ErrTooSoon = i18n.Errorf("wait a few seconds and try again")

// TestEmail sends one test message with the given settings, which need not be saved yet, so a
// form can be checked before it is stored. It is rate limited: it makes the server call out.
func (m *Manager) TestEmail(ctx context.Context, s EmailSettings) error {
	m.mu.Lock()
	if now := m.Now(); now.Sub(m.lastTest) < 3*time.Second {
		m.mu.Unlock()
		return ErrTooSoon
	}
	m.lastTest = m.Now()
	m.mu.Unlock()
	if err := s.Validate(); err != nil {
		return err
	}
	sender := m.emailSender(s)
	err := sender.SendMessage(ctx, i18n.T("[OwO! Host] Test email"),
		text(m.Host, Event{Alert: Alert{Severity: Info, Title: i18n.T("This is a test email"), Detail: i18n.T("Receiving it means the SMTP settings are correct; later alerts go to this mailbox.")}, Kind: "firing", At: m.Now()}))
	if err == nil {
		m.mu.Lock()
		saved := m.email
		m.mu.Unlock()
		if saved.Configured() && saved.Host == s.Host { // the saved channel works too
			m.mark(sender, nil)
		}
	}
	return err
}

// statusOf must be called with m.mu held.
func (m *Manager) statusOf(id, label string) ChannelStatus {
	if st := m.status[id]; st != nil {
		out := *st
		out.Label = label
		return out
	}
	return ChannelStatus{Label: label}
}

func (m *Manager) View() View { return m.ViewIn(i18n.Default()) }

// ViewIn is View with alerts and channel failures worded in l.
func (m *Manager) ViewIn(l i18n.Lang) View {
	m.mu.Lock()
	defer m.mu.Unlock()
	history := make([]Record, len(m.history))
	for i, r := range m.history { // newest first
		r.Alert = r.Alert.In(l)
		history[len(m.history)-1-i] = r
	}
	active := m.engine.Active()
	for i := range active {
		active[i] = active[i].In(l)
	}
	view := View{SchemaVersion: 1, Active: active, History: history}
	for i, c := range m.channels {
		view.Channels = append(view.Channels, m.statusOf("webhook:"+strconv.Itoa(i), c.Label()))
	}
	if m.email.Configured() {
		view.Channels = append(view.Channels, m.statusOf("email", m.email.Label()))
	}
	for i := range view.Channels {
		if err := view.Channels[i].err; err != nil {
			view.Channels[i].Error = i18n.Localize(l, err)
		}
	}
	return view
}
