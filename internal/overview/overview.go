// Package overview remembers how each account arranged its overview page, and the devices it wakes
// from there.
package overview

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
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
	return s.accounts[account]
}

// SetWidgets saves the account's layout; nil goes back to the default.
func (s *Store) SetWidgets(account string, widgets []Widget) (Page, error) {
	if len(widgets) > maxWidgets {
		return Page{}, ErrInvalid
	}
	seen := map[string]bool{}
	for _, w := range widgets {
		if !widgetID.MatchString(w.ID) || !slices.Contains(sizes, w.Size) || seen[w.ID] {
			return Page{}, ErrInvalid
		}
		seen[w.ID] = true
	}
	return s.change(account, func(p *Page) { p.Widgets = widgets })
}

// SetDevices saves the devices the account wakes.
func (s *Store) SetDevices(account string, devices []Device) (Page, error) {
	if len(devices) > maxDevices {
		return Page{}, ErrInvalid
	}
	list := make([]Device, 0, len(devices))
	seen := map[string]bool{}
	for _, d := range devices {
		name := strings.TrimSpace(d.Name)
		mac, err := schedule.ParseMAC(strings.TrimSpace(d.MAC))
		if err != nil || name == "" || utf8.RuneCountInString(name) > maxName || strings.ContainsFunc(name, unicode.IsControl) || seen[mac.String()] {
			return Page{}, ErrInvalid
		}
		seen[mac.String()] = true
		list = append(list, Device{Name: name, MAC: mac.String()})
	}
	return s.change(account, func(p *Page) { p.Devices = list })
}

func (s *Store) change(account string, edit func(*Page)) (Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.accounts)
	p := next[account]
	edit(&p)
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
