// Package overview remembers how each account arranged its overview page and the devices it wakes
// from there, and keeps both the same on paired panels when the account asks for it.
package overview

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"owohost/internal/schedule"
)

const (
	maxWidgets = 40
	maxDevices = 50
	maxName    = 64
)

var (
	// ErrInvalid is a layout or a device list the page would not have sent.
	ErrInvalid = errors.New("invalid overview")

	widgetID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	sizes    = []string{"narrow", "half", "full"}

	languageTag = regexp.MustCompile(`^[a-zA-Z]{2,3}(-[a-zA-Z0-9]{2,8})*$`)
)

// Widget is one card of the page. Which IDs exist is the page's business: an unknown one, saved by
// another version, is kept and not shown.
type Widget struct {
	ID   string `json:"id"`
	Size string `json:"size"`
}

// Device is a machine on the LAN that can be woken.
type Device struct {
	Name string `json:"name"`
	MAC  string `json:"mac"`
}

// Page is one account's overview. Without Widgets the account has the default layout; an empty list
// is a page without cards.
type Page struct {
	Widgets []Widget `json:"widgets"`
	Devices []Device `json:"devices"`
	Look    *Look    `json:"look,omitempty"` // known once the account syncs it
	Changed Changed  `json:"changed,omitzero"`
	// Links are the paired panels that keep this page the same, by the panel's ID here.
	Links map[string]Link `json:"links,omitempty"`
	// Previous is the layout another panel's replaced last, PreviousDevices the devices.
	Previous        *Former        `json:"previous,omitempty"`
	PreviousDevices *FormerDevices `json:"previousDevices,omitempty"`
	// From is that panel's name until the account arranges the page here again.
	From string `json:"from,omitempty"`
}

// Changed says when each part was last changed, on whichever panel that was.
type Changed struct {
	Widgets time.Time `json:"widgets,omitzero"`
	Devices time.Time `json:"devices,omitzero"`
	Look    time.Time `json:"look,omitzero"`
}

// Look is what the browser otherwise remembers for itself.
type Look struct {
	Theme   string `json:"theme"`
	Style   string `json:"style"`
	Lang    string `json:"lang"`
	Adapter string `json:"adapter"` // the network card on show; "" for the default one
}

// Former is a layout that was replaced.
type Former struct {
	Widgets []Widget  `json:"widgets"`
	From    string    `json:"from"` // the panel whose layout took its place
	At      time.Time `json:"at"`
}

// FormerDevices are devices that were replaced. With the same time as a Former both went at once.
type FormerDevices struct {
	Devices []Device  `json:"devices"`
	From    string    `json:"from"`
	At      time.Time `json:"at"`
}

// Replaced says what Undo brings back: the parts another panel replaced last.
type Replaced struct {
	At      time.Time `json:"at"`
	From    string    `json:"from"`
	Layout  bool      `json:"layout"`
	Devices bool      `json:"devices"`
}

func (p Page) Replaced() *Replaced {
	layout, devices := p.Previous, p.PreviousDevices
	switch {
	case layout == nil && devices == nil:
		return nil
	case devices == nil || layout != nil && layout.At.After(devices.At):
		return &Replaced{layout.At, layout.From, true, false}
	}
	return &Replaced{devices.At, devices.From, layout != nil && layout.At.Equal(devices.At), true}
}

type file struct {
	SchemaVersion int             `json:"schemaVersion"`
	Accounts      map[string]Page `json:"accounts"`
}

// Store holds every account's page in memory and in overview.json in the data directory.
type Store struct {
	mu       sync.Mutex
	path     string
	accounts map[string]Page
}

// Open reads the saved pages. A damaged file is reported with a store that starts empty.
func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "overview.json"), accounts: map[string]Page{}}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return s, fmt.Errorf("read %s: %w", s.path, err)
	}
	if f.Accounts != nil {
		s.accounts = f.Accounts
	}
	return s, nil
}

// Get is the account's page. Its lists are replaced as a whole and never changed in place.
func (s *Store) Get(account string) Page {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.page(account)
}

// maxAhead is how far the clock of another panel may be ahead of this one.
const maxAhead = 10 * time.Minute

// page is the account's page with times this host can believe. One further ahead, from a clock that
// was wrong, would win over every change made since, so it counts as changed now and is saved so.
// The caller holds the lock.
func (s *Store) page(account string) Page {
	p := s.accounts[account]
	now, wrong := time.Now().UTC(), false
	for _, t := range []*time.Time{&p.Changed.Widgets, &p.Changed.Devices, &p.Changed.Look} {
		if t.After(now.Add(maxAhead)) {
			*t, wrong = now, true
		}
	}
	if wrong {
		next := maps.Clone(s.accounts)
		next[account] = p
		s.accounts = next
		if err := s.save(next); err != nil {
			slog.Error("save the overview", "error", err)
		}
	}
	return p
}

// SetWidgets saves the account's layout; nil goes back to the default.
func (s *Store) SetWidgets(account string, widgets []Widget) (Page, error) {
	if !validWidgets(widgets) {
		return Page{}, ErrInvalid
	}
	return s.change(account, func(p *Page) bool {
		p.Widgets, p.From, p.Changed.Widgets = widgets, "", after(p.Changed.Widgets)
		return true
	})
}

func validWidgets(widgets []Widget) bool {
	seen := map[string]bool{}
	for _, w := range widgets {
		if !widgetID.MatchString(w.ID) || !slices.Contains(sizes, w.Size) || seen[w.ID] {
			return false
		}
		seen[w.ID] = true
	}
	return len(widgets) <= maxWidgets
}

// SetDevices saves the devices the account wakes.
func (s *Store) SetDevices(account string, devices []Device) (Page, error) {
	list, err := cleanDevices(devices)
	if err != nil {
		return Page{}, err
	}
	return s.change(account, func(p *Page) bool {
		p.Devices, p.Changed.Devices = list, after(p.Changed.Devices)
		return true
	})
}

// SetLook saves how the account's browsers look.
func (s *Store) SetLook(account string, look Look) (Page, error) {
	if !look.valid() {
		return Page{}, ErrInvalid
	}
	return s.change(account, func(p *Page) bool {
		if p.Look != nil && *p.Look == look {
			return false
		}
		p.Look, p.Changed.Look = &look, after(p.Changed.Look)
		return true
	})
}

func (l Look) valid() bool {
	return slices.Contains([]string{"system", "light", "dark"}, l.Theme) && slices.Contains([]string{"classic", "glass"}, l.Style) &&
		languageTag.MatchString(l.Lang) && utf8.RuneCountInString(l.Adapter) <= maxName && !strings.ContainsFunc(l.Adapter, unicode.IsControl)
}

func cleanDevices(devices []Device) ([]Device, error) {
	if len(devices) > maxDevices {
		return nil, ErrInvalid
	}
	list := make([]Device, 0, len(devices))
	seen := map[string]bool{}
	for _, d := range devices {
		name := strings.TrimSpace(d.Name)
		mac, err := schedule.ParseMAC(strings.TrimSpace(d.MAC))
		if err != nil || name == "" || utf8.RuneCountInString(name) > maxName || strings.ContainsFunc(name, unicode.IsControl) || seen[mac.String()] {
			return nil, ErrInvalid
		}
		seen[mac.String()] = true
		list = append(list, Device{Name: name, MAC: mac.String()})
	}
	return list, nil
}

// after is the time of a change made now. It is later than the one before even where that came from
// a panel whose clock is ahead, so the last change made is the one that stays.
func after(before ...time.Time) time.Time {
	now := time.Now().UTC()
	for _, t := range before {
		if !now.After(t) {
			now = t.Add(1)
		}
	}
	return now
}

// change saves what edit makes of the account's page, unless it says that nothing changed.
func (s *Store) change(account string, edit func(*Page) bool) (Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.page(account)
	next := maps.Clone(s.accounts)
	if !edit(&p) {
		return s.accounts[account], nil
	}
	next[account] = p
	if err := s.save(next); err != nil {
		return Page{}, err
	}
	s.accounts = next
	return p, nil
}

// save replaces the file in one rename.
func (s *Store) save(accounts map[string]Page) error {
	raw, err := json.Marshal(file{SchemaVersion: 1, Accounts: accounts})
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
