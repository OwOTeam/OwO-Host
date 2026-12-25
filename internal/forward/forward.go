package forward

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxRules   = 50
	maxClients = 100 // connections listed per rule
	saveEvery  = time.Minute
)

// Socket is a port some program listens on, as the operating system reports it.
type Socket struct {
	IP      string
	Port    int
	Process string // "" when the system does not tell
}

// Options are what the manager needs from the host. The zero value of a field picks the real one.
type Options struct {
	Dir string // where rules and totals are kept
	// Sockets lists the ports in use for "tcp" or "udp". It names the program in the way, and on
	// Windows it is needed to notice one: there, 0.0.0.0 can be bound over a busy specific address.
	Sockets func(protocol string) []Socket
	// Target decides which addresses may be forwarded to; CheckTarget with this host's addresses.
	Target func(ip netip.Addr) string
}

// Manager keeps the rules and runs the enabled ones.
type Manager struct {
	opts   Options
	limits limits
	ctx    context.Context
	cancel context.CancelFunc
	saved  chan struct{} // closed when the saver has stopped

	mu    sync.Mutex
	items []*item
}

type item struct {
	rule   Rule
	totals totals
	relay  *relay             // nil while disabled
	stop   context.CancelFunc // ends relay
}

// savedTotals is one rule's line in forward-stats.json.
type savedTotals struct {
	Up          int64 `json:"up"`
	Down        int64 `json:"down"`
	Connections int64 `json:"connections"`
	Failed      int64 `json:"failed"`
	Refused     int64 `json:"refused"`
	LastActive  int64 `json:"lastActive"`
}

// Open reads the rules and starts the enabled ones. A port that cannot be had now is tried again
// later, so one bad rule stops neither the others nor the panel.
func Open(opts Options) (*Manager, error) {
	if opts.Sockets == nil {
		opts.Sockets = func(string) []Socket { return nil }
	}
	if opts.Target == nil {
		opts.Target = func(ip netip.Addr) string { return CheckTarget(ip, ownAddresses()) }
	}
	m := &Manager{opts: opts, limits: usualLimits, saved: make(chan struct{})}
	var rules []Rule
	if err := readJSON(m.rulesFile(), &rules); err != nil {
		return nil, err
	}
	stats := map[string]savedTotals{}
	if err := readJSON(m.statsFile(), &stats); err != nil {
		slog.Warn("forward totals are damaged and start again", "error", err)
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	for _, rule := range rules {
		it := &item{rule: rule}
		it.totals.load(stats[rule.ID])
		if rule.Enabled {
			l, code := open(rule)
			if code != "" {
				slog.Warn("port forward cannot listen", "rule", rule.String(), "reason", code)
			}
			m.start(it, l, code)
		}
		m.items = append(m.items, it)
	}
	go m.keepTotals()
	return m, nil
}

func (m *Manager) rulesFile() string { return filepath.Join(m.opts.Dir, "forwards.json") }
func (m *Manager) statsFile() string { return filepath.Join(m.opts.Dir, "forward-stats.json") }

func (t *totals) load(s savedTotals) {
	t.up.Store(s.Up)
	t.down.Store(s.Down)
	t.connections.Store(s.Connections)
	t.failed.Store(s.Failed)
	t.refused.Store(s.Refused)
	t.lastActive.Store(s.LastActive)
}

func (t *totals) snapshot() savedTotals {
	return savedTotals{t.up.Load(), t.down.Load(), t.connections.Load(), t.failed.Load(), t.refused.Load(), t.lastActive.Load()}
}

func readJSON(file string, v any) error {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func writeJSON(file string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	temp := file + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, file)
}

// start runs an item's rule; l is its open port, or nil with the code of why not.
func (m *Manager) start(it *item, l listener, code string) {
	ctx, cancel := context.WithCancel(m.ctx)
	r := &relay{
		limits: m.limits, allow: m.opts.Target, rule: it.rule, totals: &it.totals, now: time.Now, retry: 10 * time.Second, recheck: time.Minute,
		done: make(chan struct{}), conns: map[*conn]struct{}{},
	}
	r.setListening(code)
	it.relay, it.stop = r, cancel
	go r.run(ctx, l)
}

// end stops an item's relay and waits until its port is free.
func (it *item) end() {
	if it.relay != nil {
		it.stop()
		<-it.relay.done
		it.relay, it.stop = nil, nil
	}
}

// keepTotals writes the counters now and then, when they changed.
func (m *Manager) keepTotals() {
	defer close(m.saved)
	var last map[string]savedTotals
	for {
		more := wait(m.ctx, saveEvery)
		m.mu.Lock()
		now := map[string]savedTotals{}
		for _, it := range m.items {
			now[it.rule.ID] = it.totals.snapshot()
		}
		m.mu.Unlock()
		if !equalTotals(last, now) {
			if err := writeJSON(m.statsFile(), now); err != nil {
				slog.Error("save forward totals", "error", err)
			} else {
				last = now
			}
		}
		if !more {
			return
		}
	}
}

func equalTotals(a, b map[string]savedTotals) bool {
	if a == nil || len(a) != len(b) {
		return false
	}
	for id, t := range b {
		if a[id] != t {
			return false
		}
	}
	return true
}

// Close ends every forward, frees the ports and saves the totals. A nil manager has nothing to do.
func (m *Manager) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	for _, it := range m.items {
		it.end()
	}
	m.mu.Unlock()
	m.cancel()
	<-m.saved
}

// Check is what is known about a rule before it is added. Codes are "" when fine.
type Check struct {
	Listen  string `json:"listen"`
	Process string `json:"process,omitempty"` // the program that has the port
	Target  string `json:"target"`
}

// Check tests both ends of a rule without keeping it. The second result is a code for a rule that
// makes no sense at all.
func (m *Manager) Check(ctx context.Context, rule Rule) (Check, string) {
	m.mu.Lock()
	code := m.validate(&rule)
	m.mu.Unlock()
	if code == CodeDuplicate {
		return Check{Listen: code, Target: probe(ctx, rule)}, ""
	}
	if code != "" {
		return Check{}, code
	}
	l, c := m.take(rule)
	if l != nil {
		l.Close()
	}
	c.Target = probe(ctx, rule)
	return c, ""
}

// validate checks a new rule against the host and the other rules. Callers hold the lock.
func (m *Manager) validate(rule *Rule) string {
	if code := rule.normalize(); code != "" {
		return code
	}
	if code := CheckListen(netip.MustParseAddr(rule.ListenIP)); code != "" {
		return code
	}
	if code := m.opts.Target(netip.MustParseAddr(rule.TargetIP)); code != "" {
		return code
	}
	if slices.ContainsFunc(m.items, func(it *item) bool { return it.rule.ID != rule.ID && it.rule.overlaps(*rule) }) {
		return CodeDuplicate
	}
	return ""
}

// take opens the rule's port, or says who has it.
func (m *Manager) take(rule Rule) (listener, Check) {
	sockets := m.opts.Sockets(rule.Protocol) // before opening, so the port taken here is not among them
	l, code := open(rule)
	if code != "" && code != CodePortInUse {
		return nil, Check{Listen: code}
	}
	i := slices.IndexFunc(sockets, func(s Socket) bool { return s.Port == rule.ListenPort && sharesAddress(s.IP, rule.ListenIP) })
	if i < 0 && l != nil {
		return l, Check{}
	}
	if l != nil {
		l.Close()
	}
	c := Check{Listen: CodePortInUse}
	if i >= 0 {
		c.Process = sockets[i].Process
	}
	return nil, c
}

// Add checks, keeps and starts a rule. A target that does not answer needs force, since it may
// just be switched off; a port that cannot be had is refused either way.
func (m *Manager) Add(ctx context.Context, rule Rule, force bool) (Rule, Check, string) {
	rule.ID, rule.Enabled = strings.ToLower(rand.Text()[:10]), true
	m.mu.Lock()
	code := m.validate(&rule)
	m.mu.Unlock()
	if code != "" {
		return rule, Check{}, code
	}
	// The probe can take seconds, so it runs before the lock that the page's reads need.
	target := probe(ctx, rule)
	if !force && (target == CodeClosed || target == CodeUnreachable) {
		return rule, Check{Target: target}, target
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if code := m.validate(&rule); code != "" {
		return rule, Check{Target: target}, code
	}
	if len(m.items) >= maxRules {
		return rule, Check{}, CodeTooMany
	}
	l, c := m.take(rule)
	c.Target = target
	if c.Listen != "" {
		return rule, c, c.Listen
	}
	it := &item{rule: rule}
	if err := m.save(append(slices.Clone(m.items), it)); err != nil {
		l.Close()
		return rule, c, CodeSaveFailed
	}
	m.start(it, l, "")
	return rule, c, ""
}

// save writes the rules of items, then makes them the current ones.
func (m *Manager) save(items []*item) error {
	rules := make([]Rule, len(items))
	for i, it := range items {
		rules[i] = it.rule
	}
	if err := writeJSON(m.rulesFile(), rules); err != nil {
		slog.Error("save port forwards", "error", err)
		return err
	}
	m.items = items
	return nil
}

func (m *Manager) find(id string) int {
	return slices.IndexFunc(m.items, func(it *item) bool { return it.rule.ID == id })
}

// Enable turns a rule on or off. Turning it on needs the port to be free.
func (m *Manager) Enable(id string, on bool) (Rule, Check, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.find(id)
	if i < 0 {
		return Rule{}, Check{}, CodeNotFound
	}
	it := m.items[i]
	if it.rule.Enabled == on {
		return it.rule, Check{}, ""
	}
	var l listener
	if on {
		var c Check
		if l, c = m.take(it.rule); c.Listen != "" {
			return it.rule, c, c.Listen
		}
	}
	it.rule.Enabled = on
	if m.save(m.items) != nil {
		it.rule.Enabled = !on
		if l != nil {
			l.Close()
		}
		return it.rule, Check{}, CodeSaveFailed
	}
	if on {
		m.start(it, l, "")
	} else {
		it.end()
	}
	return it.rule, Check{}, ""
}

// Remove ends a rule and forgets it with its totals.
func (m *Manager) Remove(id string) (Rule, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.find(id)
	if i < 0 {
		return Rule{}, CodeNotFound
	}
	it := m.items[i]
	if m.save(slices.Delete(slices.Clone(m.items), i, i+1)) != nil {
		return it.rule, CodeSaveFailed
	}
	it.end()
	return it.rule, ""
}

// Probe checks a rule's target now.
func (m *Manager) Probe(ctx context.Context, id string) string {
	m.mu.Lock()
	i := m.find(id)
	if i < 0 {
		m.mu.Unlock()
		return CodeNotFound
	}
	rule, r := m.items[i].rule, m.items[i].relay
	m.mu.Unlock()
	if r == nil {
		if code := refused(m.opts.Target, rule); code != "" {
			return code
		}
		return probe(ctx, rule)
	}
	return r.probeTarget(ctx)
}

// Status is a rule with how it is doing.
type Status struct {
	Rule
	ListenCode      string     `json:"listenCode"` // "" while listening, or while disabled
	ListeningSince  *time.Time `json:"listeningSince"`
	TargetCode      string     `json:"targetCode"`
	TargetCheckedAt *time.Time `json:"targetCheckedAt"` // null before the first check
	Active          int        `json:"active"`          // connections now
	Connections     int64      `json:"connections"`     // since the rule was added
	Failed          int64      `json:"failed"`          // the target did not take them
	Refused         int64      `json:"refused"`         // over the limit
	Up              int64      `json:"up"`
	Down            int64      `json:"down"`
	LastActiveAt    *time.Time `json:"lastActiveAt"`
	Clients         []Client   `json:"clients"` // the newest ones
}

type Client struct {
	Address string    `json:"address"`
	Since   time.Time `json:"since"`
	Up      int64     `json:"up"`
	Down    int64     `json:"down"`
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	t = t.UTC()
	return &t
}

// List returns every rule in the order they were added.
func (m *Manager) List() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Status, 0, len(m.items))
	for _, it := range m.items {
		t := it.totals.snapshot()
		s := Status{Rule: it.rule, Connections: t.Connections, Failed: t.Failed, Refused: t.Refused, Up: t.Up, Down: t.Down, Clients: []Client{}}
		if t.LastActive > 0 {
			s.LastActiveAt = timeOrNil(time.Unix(t.LastActive, 0))
		}
		if it.relay != nil {
			it.relay.describe(&s)
		}
		out = append(out, s)
	}
	return out
}

func (r *relay) describe(s *Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s.ListenCode, s.ListeningSince = r.listenCode, timeOrNil(r.listening)
	s.TargetCode, s.TargetCheckedAt = r.targetCode, timeOrNil(r.targetAt)
	s.Active = len(r.conns)
	for c := range r.conns {
		s.Clients = append(s.Clients, Client{c.client.String(), c.since.UTC(), c.up.Load(), c.down.Load()})
	}
	slices.SortFunc(s.Clients, func(a, b Client) int {
		return cmp.Or(b.Since.Compare(a.Since), strings.Compare(a.Address, b.Address))
	})
	s.Clients = s.Clients[:min(len(s.Clients), maxClients)]
}
