// Package paneltitle keeps the name the administrator gives this panel, so that several open
// panels can be told apart in the browser. It is a label only and is shown before login too.
package paneltitle

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// MaxLength is the longest title, in characters.
const MaxLength = 40

// ErrInvalid is a title that is too long or contains control characters.
var ErrInvalid = errors.New("invalid title")

type file struct {
	SchemaVersion int    `json:"schemaVersion"`
	Title         string `json:"title"`
}

// Store holds the title in memory and in title.json in the data directory.
type Store struct {
	mu    sync.Mutex
	path  string
	title string
}

// Open reads the saved title. A missing file means no title; a damaged one is reported and
// treated as no title, so the panel still starts.
func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "title.json")}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return s, err
	}
	if clean, err := Clean(f.Title); err == nil {
		s.title = clean
	}
	return s, nil
}

// Clean trims a title and checks it; an empty title means none.
func Clean(title string) (string, error) {
	title = strings.TrimSpace(title)
	if utf8.RuneCountInString(title) > MaxLength || strings.ContainsFunc(title, unicode.IsControl) {
		return "", ErrInvalid
	}
	return title, nil
}

func (s *Store) Get() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.title
}

// Set saves a title, or removes it when title is empty. The file is replaced in one rename.
func (s *Store) Set(title string) (string, error) {
	clean, err := Clean(title)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(file{SchemaVersion: 1, Title: clean})
	if err != nil {
		return "", err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	s.title = clean
	return clean, nil
}
