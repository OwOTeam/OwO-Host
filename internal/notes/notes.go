// Package notes keeps a short free-text note per VM, outside the VM's own files.
package notes

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

const MaxRunes = 200

var ErrTooLong = errors.New("note is too long")

type Store struct {
	mu    sync.RWMutex
	path  string // empty keeps notes in memory only
	notes map[string]string
}

// Open loads notes.json from dir. An empty dir keeps notes in memory.
func Open(dir string) (*Store, error) {
	s := &Store{notes: map[string]string{}}
	if dir == "" {
		return s, nil
	}
	s.path = filepath.Join(dir, "notes.json")
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.notes); err != nil {
		return nil, err
	}
	return s, nil
}

// Get returns "" for a VM without a note. A nil store has no notes.
func (s *Store) Get(id string) string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.notes[id]
}

// Set trims the text; empty text removes the note.
func (s *Store) Set(id, text string) error {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > MaxRunes {
		return ErrTooLong
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]string, len(s.notes)+1)
	for k, v := range s.notes {
		next[k] = v
	}
	if text == "" {
		delete(next, id)
	} else {
		next[id] = text
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.notes = next
	return nil
}

// save writes a temporary file first so a crash never leaves a half-written notes.json.
func (s *Store) save(notes map[string]string) error {
	if s.path == "" {
		return nil
	}
	raw, err := json.MarshalIndent(notes, "", "  ")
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
	return os.Rename(tmp, s.path)
}
