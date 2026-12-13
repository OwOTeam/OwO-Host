// Package connections keeps the terminal targets the administrator saved: a program on this host or
// a shell on another host over SSH. Passwords are never stored; a saved SSH target uses a stored key
// or asks for the password each time.
package connections

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalid  = errors.New("invalid connection")
	ErrNotFound = errors.New("no such connection")
)

type Connection struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // "local" or "ssh"
	// local
	Program string   `json:"program,omitempty"`
	Args    []string `json:"args,omitempty"`
	// ssh
	Host  string `json:"host,omitempty"`
	Port  int    `json:"port,omitempty"`
	User  string `json:"user,omitempty"`
	Auth  string `json:"auth,omitempty"` // "key" or "password"
	KeyID string `json:"keyId,omitempty"`
}

func plain(s string, max int) bool {
	return s != "" && utf8.RuneCountInString(s) <= max && strings.TrimSpace(s) == s &&
		!strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) })
}

// Valid checks the fields that do not depend on this host; whether a program exists is checked by
// whoever saves it.
func (c Connection) Valid() bool {
	if !plain(c.Name, 60) {
		return false
	}
	switch c.Kind {
	case "local":
		return c.Program != "" && len(c.Args) <= 32 && !slices.ContainsFunc(c.Args, func(a string) bool {
			return len(a) > 1024 || strings.ContainsRune(a, 0)
		})
	case "ssh":
		hostOK := plain(c.Host, 253) && !strings.ContainsAny(c.Host, " /@")
		userOK := plain(c.User, 64) && !strings.ContainsAny(c.User, " @:")
		authOK := c.Auth == "password" || (c.Auth == "key" && c.KeyID != "")
		return hostOK && userOK && c.Port >= 1 && c.Port <= 65535 && authOK
	}
	return false
}

// Store is connections.json in the data directory.
type Store struct {
	path string
	mu   sync.Mutex
}

func Open(dataDir string) *Store { return &Store{path: filepath.Join(dataDir, "connections.json")} }

func (s *Store) load() ([]Connection, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return []Connection{}, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Connection
	return list, json.Unmarshal(data, &list)
}

func (s *Store) save(list []Connection) error {
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(s.path), "connections.*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), s.path)
}

func (s *Store) List() ([]Connection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Store) Get(id string) (Connection, error) {
	list, err := s.List()
	if err != nil {
		return Connection{}, err
	}
	i := slices.IndexFunc(list, func(c Connection) bool { return c.ID == id })
	if i < 0 {
		return Connection{}, ErrNotFound
	}
	return list[i], nil
}

// Save adds c when its ID is empty, otherwise replaces the one with that ID.
func (s *Store) Save(c Connection) (Connection, error) {
	if !c.Valid() {
		return Connection{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.load()
	if err != nil {
		return Connection{}, err
	}
	if c.ID == "" {
		c.ID = rand.Text()[:12]
		list = append(list, c)
	} else {
		i := slices.IndexFunc(list, func(o Connection) bool { return o.ID == c.ID })
		if i < 0 {
			return Connection{}, ErrNotFound
		}
		list[i] = c
	}
	return c, s.save(list)
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.load()
	if err != nil {
		return err
	}
	kept := slices.DeleteFunc(list, func(c Connection) bool { return c.ID == id })
	if len(kept) == len(list) {
		return ErrNotFound
	}
	return s.save(kept)
}
