package ddns

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"owohost/internal/secret"
)

const (
	maxBindings     = 20
	defaultInterval = 5
	retryAfter      = 5 * time.Minute // after a failure, unless the interval is shorter
	checkTimeout    = 2 * time.Minute
)

// Intervals are the minutes between checks the page offers.
var Intervals = []int{1, 5, 10, 30, 60}

// Change is something worth a line in the journal: an address that was set, or a new failure.
type Change struct {
	Binding Binding
	From    string // the address before, "" for a new record
	Code    string // "" when the update worked
}

// Options are the service's surroundings.
type Options struct {
	Dir      string
	Provider Provider
	PublicIP func(ctx context.Context, ipv6 bool) (netip.Addr, error)
	Report   func(Change)
}

// Service holds the bindings and checks them regularly.
type Service struct {
	opts    Options
	now     func() time.Time
	running sync.Mutex    // one check, or one change at the provider, at a time
	writing sync.Mutex    // held while a check writes a record, and to stop it from writing one
	wake    chan struct{} // the interval changed, or there is something new to check

	mu        sync.Mutex
	token     string
	interval  int
	bindings  []Binding
	states    map[string]state
	ipv4      string
	ipv6      string
	checkedAt time.Time
	nextAt    time.Time
}

// state is how a binding's last check went; it starts empty after a restart.
type state struct {
	checkedAt    time.Time
	code, detail string
}

// file is ddns.json. The token is protected like the mail password.
type file struct {
	Token    []byte    `json:"token,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	Interval int       `json:"intervalMinutes"`
	Bindings []Binding `json:"bindings"`
}

// Open reads the settings. A token that cannot be decrypted counts as none.
func Open(opts Options) (*Service, error) {
	s := &Service{opts: opts, now: time.Now, wake: make(chan struct{}, 1), interval: defaultInterval, states: map[string]state{}}
	data, err := os.ReadFile(s.path())
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("ddns.json is damaged: %w", err)
	}
	s.bindings = f.Bindings
	if slices.Contains(Intervals, f.Interval) {
		s.interval = f.Interval
	}
	if len(f.Token) > 0 {
		plain, err := secret.Unprotect(f.Token, f.Kind)
		if err != nil {
			slog.Warn("the DNS token cannot be read; enter it again", "error", err)
		}
		s.token = string(plain)
	}
	return s, nil
}

func (s *Service) path() string { return filepath.Join(s.opts.Dir, "ddns.json") }

// save writes the given settings and makes them current. Callers hold mu.
func (s *Service) save(token string, interval int, bindings []Binding) error {
	f := file{Interval: interval, Bindings: bindings}
	write := func() (err error) {
		if token != "" {
			if f.Token, f.Kind, err = secret.Protect([]byte(token)); err != nil {
				return err
			}
		}
		data, err := json.MarshalIndent(f, "", "  ")
		if err != nil {
			return err
		}
		temp := s.path() + ".tmp"
		if err := os.WriteFile(temp, data, 0o600); err != nil {
			return err
		}
		return os.Rename(temp, s.path())
	}
	if err := write(); err != nil {
		slog.Error("save DNS settings", "error", err)
		return fail(CodeSaveFailed)
	}
	s.token, s.interval, s.bindings = token, interval, bindings
	return nil
}

func (s *Service) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run checks now and then until ctx ends.
func (s *Service) Run(ctx context.Context) {
	for {
		ok := s.Check(ctx)
		s.mu.Lock()
		pause := time.Duration(s.interval) * time.Minute
		if !ok {
			pause = min(pause, retryAfter)
		}
		s.nextAt = s.now().Add(pause)
		s.mu.Unlock()
		timer := time.NewTimer(pause)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-s.wake:
			timer.Stop()
		}
	}
}

// Check brings every enabled record up to date now and reports whether all went well.
func (s *Service) Check(ctx context.Context) bool {
	s.running.Lock()
	defer s.running.Unlock()
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	s.mu.Lock()
	token := s.token
	todo := slices.DeleteFunc(slices.Clone(s.bindings), func(b Binding) bool { return !b.Enabled })
	s.mu.Unlock()
	if token == "" || len(todo) == 0 {
		return true
	}
	ips := map[string]netip.Addr{}
	for _, kind := range []string{"A", "AAAA"} {
		if slices.ContainsFunc(todo, func(b Binding) bool { return b.Type == kind }) {
			ips[kind], _ = s.address(ctx, kind)
		}
	}
	allOK := true
	for _, b := range todo {
		before, changed, err := Record{}, false, fail(CodeNoPublicIP)
		if ip := ips[b.Type]; ip.IsValid() {
			before, changed, err = s.sync(ctx, token, b, ip)
		}
		if ctx.Err() == context.Canceled {
			return false // the panel stops; that is not the record's failure
		}
		if errors.Is(err, errStopped) {
			continue
		}
		allOK = allOK && err == nil
		s.finish(b, ips[b.Type], before, changed, err)
	}
	s.mu.Lock()
	s.checkedAt = s.now()
	s.mu.Unlock()
	return allOK
}

// address looks up the public address for a record type and remembers it for the page.
func (s *Service) address(ctx context.Context, kind string) (netip.Addr, error) {
	ip, err := s.opts.PublicIP(ctx, family(kind))
	text := ""
	if err == nil {
		text = ip.String()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if family(kind) {
		s.ipv6 = text
	} else {
		s.ipv4 = text
	}
	return ip, err
}

// sync makes the provider's record say ip. It reads the record first, so a change made elsewhere
// is noticed and an unchanged address costs no write. before is the record it found.
//
// A check can take minutes, so right before a write it looks whether the binding still stands: once
// Enable, Remove or ForgetToken has returned, nothing of the kind is written any more.
func (s *Service) sync(ctx context.Context, token string, b Binding, ip netip.Addr) (before Record, changed bool, err error) {
	found, err := s.opts.Provider.Find(ctx, token, b.ZoneID, b.Type, b.Name)
	switch {
	case err != nil:
		return before, false, err
	case len(found) > 1:
		return before, false, fail(CodeMultiple)
	case len(found) == 0:
		before.Proxied = b.Proxied
		return before, true, s.write(token, b, func() error {
			return s.opts.Provider.Create(ctx, token, b.ZoneID, Record{Type: b.Type, Name: b.Name, Content: ip.String(), Proxied: b.Proxied})
		})
	case sameIP(found[0].Content, ip):
		return found[0], false, nil
	}
	r := found[0]
	r.Content = ip.String()
	return found[0], true, s.write(token, b, func() error { return s.opts.Provider.Update(ctx, token, b.ZoneID, r, nil) })
}

// errStopped means the binding was turned off or removed, or the token taken away, during a check.
var errStopped = errors.New("stopped meanwhile")

func (s *Service) write(token string, b Binding, change func() error) error {
	s.writing.Lock()
	defer s.writing.Unlock()
	s.mu.Lock()
	stands := s.token == token && slices.ContainsFunc(s.bindings, func(x Binding) bool { return x.ID == b.ID && x.Enabled })
	s.mu.Unlock()
	if !stands {
		return errStopped
	}
	return change()
}

func sameIP(text string, ip netip.Addr) bool {
	a, err := netip.ParseAddr(text)
	return err == nil && a == ip
}

// finish keeps the outcome of one check and reports it when it is news.
func (s *Service) finish(b Binding, ip netip.Addr, before Record, changed bool, err error) {
	s.mu.Lock()
	i := slices.IndexFunc(s.bindings, func(x Binding) bool { return x.ID == b.ID })
	if i < 0 {
		s.mu.Unlock()
		return // removed meanwhile
	}
	last := s.states[b.ID]
	next := state{checkedAt: s.now()}
	if err != nil {
		e := AsError(err)
		next.code, next.detail = e.Code, e.Detail
	} else if changed || s.bindings[i].IP != ip.String() || s.bindings[i].Proxied != before.Proxied {
		list := slices.Clone(s.bindings)
		list[i].IP, list[i].Proxied = ip.String(), before.Proxied
		if changed {
			list[i].UpdatedAt = s.now().UTC()
		}
		// The record is right even when this fails; only the page's times would be missing later.
		s.save(s.token, s.interval, list)
		b = list[i]
	}
	s.states[b.ID] = next
	s.mu.Unlock()
	if err == nil && changed {
		slog.Info("DNS record updated", "name", b.Name, "type", b.Type)
	}
	if (err == nil && changed) || (next.code != "" && next.code != last.code) {
		s.opts.Report(Change{Binding: b, From: before.Content, Code: next.code})
	}
}

// SetToken tries the token by listing its zones, then keeps it.
func (s *Service) SetToken(ctx context.Context, raw string) error {
	token, err := cleanToken(raw)
	if err != nil {
		return err
	}
	zones, err := s.opts.Provider.Zones(ctx, token)
	if err != nil {
		return err
	}
	if len(zones) == 0 {
		return fail(CodeNoZones)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.save(token, s.interval, s.bindings); err != nil {
		return err
	}
	s.poke()
	return nil
}

// ForgetToken removes the token; the bindings stay and wait for another.
func (s *Service) ForgetToken() error {
	s.writing.Lock()
	defer s.writing.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save("", s.interval, s.bindings)
}

func (s *Service) SetInterval(minutes int) error {
	if !slices.Contains(Intervals, minutes) {
		return fail(CodeInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.save(s.token, minutes, s.bindings); err != nil {
		return err
	}
	s.poke()
	return nil
}

func (s *Service) currentToken() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token == "" {
		return "", fail(CodeNoToken)
	}
	return s.token, nil
}

// Zones lists what the token can manage.
func (s *Service) Zones(ctx context.Context) ([]Zone, error) {
	token, err := s.currentToken()
	if err != nil {
		return nil, err
	}
	return s.opts.Provider.Zones(ctx, token)
}

// ZoneRecords lists existing A and AAAA records in the selected zone.
func (s *Service) ZoneRecords(ctx context.Context, zoneID string) ([]Record, error) {
	token, err := s.currentToken()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(zoneID) == "" {
		return nil, fail(CodeZone)
	}
	found, err := s.opts.Provider.List(ctx, token, zoneID)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(found)
	if out == nil {
		out = []Record{}
	}
	slices.SortFunc(out, func(a, b Record) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Type, b.Type)
	})
	return out, nil
}

// NewBinding is what the page asks for.
type NewBinding struct {
	ZoneID    string `json:"zoneId"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Proxied   bool   `json:"proxied"`
	Overwrite bool   `json:"overwrite"` // the administrator saw the record that exists
}

// Add points a name at this host and keeps it there. A record that says something else is left
// alone until Overwrite: the error's detail is its address.
func (s *Service) Add(ctx context.Context, n NewBinding) (Binding, error) {
	token, err := s.currentToken()
	if err != nil {
		return Binding{}, err
	}
	if n.Type != "A" && n.Type != "AAAA" {
		return Binding{}, fail(CodeInvalid)
	}
	zones, err := s.opts.Provider.Zones(ctx, token)
	if err != nil {
		return Binding{}, err
	}
	z := slices.IndexFunc(zones, func(z Zone) bool { return z.ID == n.ZoneID })
	if z < 0 {
		return Binding{}, fail(CodeZone)
	}
	name, err := fullName(n.Name, zones[z].Name)
	if err != nil {
		return Binding{}, err
	}
	b := Binding{ID: strings.ToLower(rand.Text()[:10]), ZoneID: n.ZoneID, Zone: zones[z].Name, Name: name, Type: n.Type, Proxied: n.Proxied, Enabled: true}

	s.running.Lock()
	defer s.running.Unlock()
	if err := s.roomFor(b); err != nil {
		return b, err
	}
	ip, err := s.address(ctx, b.Type)
	if err != nil {
		return b, err
	}
	found, err := s.opts.Provider.Find(ctx, token, b.ZoneID, b.Type, b.Name)
	if err != nil {
		return b, err
	}
	changed := true
	switch {
	case len(found) > 1:
		return b, fail(CodeMultiple)
	case len(found) == 0:
		err = s.opts.Provider.Create(ctx, token, b.ZoneID, Record{Type: b.Type, Name: b.Name, Content: ip.String(), Proxied: b.Proxied})
	case sameIP(found[0].Content, ip) && found[0].Proxied == b.Proxied:
		changed = false
	case !n.Overwrite:
		return b, &Error{Code: CodeRecordExists, Detail: found[0].Content}
	default:
		r := found[0]
		r.Content = ip.String()
		err = s.opts.Provider.Update(ctx, token, b.ZoneID, r, &b.Proxied)
	}
	if err != nil {
		return b, err
	}
	b.IP = ip.String()
	if changed {
		b.UpdatedAt = s.now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.save(s.token, s.interval, append(slices.Clone(s.bindings), b)); err != nil {
		return b, err
	}
	s.states[b.ID] = state{checkedAt: s.now()}
	return b, nil
}

func (s *Service) roomFor(b Binding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.bindings, func(x Binding) bool { return x.Name == b.Name && x.Type == b.Type }) {
		return fail(CodeDuplicate)
	}
	if len(s.bindings) >= maxBindings {
		return fail(CodeTooMany)
	}
	return nil
}

// Enable starts or stops updating a record; the record itself stays as it is.
func (s *Service) Enable(id string, on bool) (Binding, error) {
	s.writing.Lock()
	defer s.writing.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.Clone(s.bindings)
	i := slices.IndexFunc(list, func(b Binding) bool { return b.ID == id })
	if i < 0 {
		return Binding{}, fail(CodeNotFound)
	}
	list[i].Enabled = on
	if err := s.save(s.token, s.interval, list); err != nil {
		return list[i], err
	}
	if on {
		s.poke()
	}
	return list[i], nil
}

// Remove stops updating a record and forgets it. The record stays at the provider.
func (s *Service) Remove(id string) (Binding, error) {
	s.writing.Lock()
	defer s.writing.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.bindings, func(b Binding) bool { return b.ID == id })
	if i < 0 {
		return Binding{}, fail(CodeNotFound)
	}
	b := s.bindings[i]
	if err := s.save(s.token, s.interval, slices.Delete(slices.Clone(s.bindings), i, i+1)); err != nil {
		return b, err
	}
	delete(s.states, id)
	return b, nil
}

// View is what the page shows. The token itself never leaves the service.
type View struct {
	TokenSet  bool         `json:"tokenSet"`
	Interval  int          `json:"intervalMinutes"`
	Intervals []int        `json:"intervals"`
	IPv4      string       `json:"ipv4"` // "" when unknown
	IPv6      string       `json:"ipv6"`
	CheckedAt time.Time    `json:"checkedAt,omitzero"`
	NextAt    time.Time    `json:"nextAt,omitzero"`
	Records   []RecordView `json:"records"`
}

type RecordView struct {
	Binding
	CheckedAt time.Time `json:"checkedAt,omitzero"` // missing before the first check
	Code      string    `json:"code"`               // "" when the record is right
	Detail    string    `json:"detail,omitempty"`
}

func (s *Service) View() View {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := View{
		TokenSet: s.token != "", Interval: s.interval, Intervals: Intervals, IPv4: s.ipv4, IPv6: s.ipv6,
		CheckedAt: s.checkedAt.UTC(), NextAt: s.nextAt.UTC(), Records: []RecordView{},
	}
	for _, b := range s.bindings {
		st := s.states[b.ID]
		v.Records = append(v.Records, RecordView{b, st.checkedAt.UTC(), st.code, st.detail})
	}
	return v
}
