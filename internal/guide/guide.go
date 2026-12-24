// Package guide remembers how much of the panel each account wants to see, whether it has been
// through the first-use guide and whether it ignores that VMware is missing. A tier only hides pages and buttons; what an account may do is
// decided by package access.
package guide

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// Tiers, from the fewest functions to all of them. Each includes the ones before it.
const (
	Basic    = "basic"
	Standard = "standard"
	Full     = "full"
)

var tiers = []string{Basic, Standard, Full}

// ErrInvalid is a tier that does not exist.
var ErrInvalid = errors.New("invalid tier")

// Profile is one account's choice.
type Profile struct {
	Tier string `json:"tier"`
	Done bool   `json:"done"` // the guide was finished or skipped
	// IgnoreVMware turns off the reminder that VMware Workstation is not installed.
	IgnoreVMware bool `json:"ignoreVmware,omitempty"`
	// LookSeen: the account knows the interface styles, from the guide or the notice after an update.
	LookSeen bool `json:"lookSeen,omitempty"`
}

// Change is what a request sets of a profile; what it leaves out stays.
type Change struct {
	Tier         *string `json:"tier"`
	Done         *bool   `json:"done"`
	IgnoreVMware *bool   `json:"ignoreVmware"`
	LookSeen     *bool   `json:"lookSeen"`
}

type file struct {
	SchemaVersion int                `json:"schemaVersion"`
	Accounts      map[string]Profile `json:"accounts"`
}

// Store holds every profile in memory and in guide.json in the data directory.
type Store struct {
	mu       sync.Mutex
	path     string
	accounts map[string]Profile
}

// Open reads the saved profiles. Without a readable file it starts one in which the known accounts,
// those that used the panel before it had a guide, keep everything and are not asked. A damaged
// file is set aside and reported; the store works either way.
func Open(dir string, known []string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "guide.json"), accounts: map[string]Profile{}}
	raw, err := os.ReadFile(s.path)
	if err == nil {
		var f file
		if err = json.Unmarshal(raw, &f); err == nil {
			for name, p := range f.Accounts {
				if slices.Contains(tiers, p.Tier) {
					s.accounts[name] = p
				}
			}
			return s, nil
		}
		err = fmt.Errorf("read %s: %w", s.path, err)
		if moveErr := os.Rename(s.path, s.path+".damaged"); moveErr != nil {
			err = errors.Join(err, moveErr)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	} else {
		return s, err
	}
	for _, name := range known {
		s.accounts[name] = Profile{Tier: Full, Done: true}
	}
	return s, errors.Join(err, s.save(s.accounts))
}

// Get is the account's profile. A new account starts at Standard and has the guide ahead of it.
func (s *Store) Get(account string) Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.get(account)
}

func (s *Store) get(account string) Profile {
	if p, ok := s.accounts[account]; ok {
		return p
	}
	return Profile{Tier: Standard}
}

// Change saves what c sets in the account's profile and returns the result.
func (s *Store) Change(account string, c Change) (Profile, error) {
	if c.Tier != nil && !slices.Contains(tiers, *c.Tier) {
		return Profile{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.get(account)
	if c.Tier != nil {
		p.Tier = *c.Tier
	}
	if c.Done != nil {
		p.Done = *c.Done
	}
	if c.IgnoreVMware != nil {
		p.IgnoreVMware = *c.IgnoreVMware
	}
	if c.LookSeen != nil {
		p.LookSeen = *c.LookSeen
	}
	next := maps.Clone(s.accounts)
	next[account] = p
	if err := s.save(next); err != nil {
		return Profile{}, err
	}
	s.accounts = next
	return p, nil
}

// VMwareFound turns every account's reminder back on once Workstation is installed, so that
// removing it later is reported again.
func (s *Store) VMwareFound() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.accounts)
	changed := false
	for name, p := range next {
		if p.IgnoreVMware {
			p.IgnoreVMware, changed = false, true
			next[name] = p
		}
	}
	if !changed {
		return nil
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.accounts = next
	return nil
}

// save replaces the file in one rename.
func (s *Store) save(accounts map[string]Profile) error {
	raw, err := json.Marshal(file{SchemaVersion: 1, Accounts: accounts})
	if err != nil {
		return err
	}
	// A first run has no data directory yet.
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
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
