// Package groups sorts virtual machines into folders of the administrator's choice. It only affects
// how the panel lists them: files and Workstation's own library stay as they are.
package groups

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"
)

const (
	maxName   = 40
	maxGroups = 50
)

var (
	ErrName     = errors.New("group name is not valid")
	ErrExists   = errors.New("group name is taken")
	ErrTooMany  = errors.New("too many groups")
	ErrNotFound = errors.New("no such group")
)

type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type data struct {
	Groups  []Group           `json:"groups"`
	Members map[string]string `json:"members"` // machine ID → group ID
}

// Store is groups.json in the data directory.
type Store struct {
	path string
	mu   sync.Mutex
	cur  data
}

func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "groups.json"), cur: data{Members: map[string]string{}}}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.cur); err != nil {
		return nil, err
	}
	if s.cur.Members == nil {
		s.cur.Members = map[string]string{}
	}
	return s, nil
}

// List returns the groups in the order they were made. A nil store has none.
func (s *Store) List() []Group {
	if s == nil {
		return []Group{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Group{}, s.cur.Groups...)
}

// Of returns the group of a machine, "" when it is in none.
func (s *Store) Of(machine string) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur.Members[machine]
}

// change edits a copy and makes it current once it is on disk.
func (s *Store) change(edit func(*data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := data{slices.Clone(s.cur.Groups), maps.Clone(s.cur.Members)}
	if err := edit(&next); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temp, s.path); err != nil {
		return err
	}
	s.cur = next
	return nil
}

// check tidies a name and refuses one another group has.
func (d *data) check(name, id string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > maxName || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrName
	}
	if slices.ContainsFunc(d.Groups, func(g Group) bool { return g.ID != id && strings.EqualFold(g.Name, name) }) {
		return "", ErrExists
	}
	return name, nil
}

func (d *data) find(id string) int {
	return slices.IndexFunc(d.Groups, func(g Group) bool { return g.ID == id })
}

func (s *Store) Create(name string) (Group, error) {
	g := Group{ID: strings.ToLower(rand.Text()[:10])}
	return g, s.change(func(d *data) (err error) {
		if len(d.Groups) >= maxGroups {
			return ErrTooMany
		}
		if g.Name, err = d.check(name, ""); err != nil {
			return err
		}
		d.Groups = append(d.Groups, g)
		return nil
	})
}

func (s *Store) Rename(id, name string) error {
	return s.change(func(d *data) error {
		i := d.find(id)
		if i < 0 {
			return ErrNotFound
		}
		name, err := d.check(name, id)
		if err == nil {
			d.Groups[i].Name = name
		}
		return err
	})
}

// Delete removes a group; its machines are then in none.
func (s *Store) Delete(id string) error {
	return s.change(func(d *data) error {
		i := d.find(id)
		if i < 0 {
			return ErrNotFound
		}
		d.Groups = slices.Delete(d.Groups, i, i+1)
		maps.DeleteFunc(d.Members, func(_, group string) bool { return group == id })
		return nil
	})
}

// Move puts a machine into a group, or with "" into none.
func (s *Store) Move(machine, group string) error {
	return s.change(func(d *data) error {
		if group == "" {
			delete(d.Members, machine)
			return nil
		}
		if d.find(group) < 0 {
			return ErrNotFound
		}
		d.Members[machine] = group
		return nil
	})
}
