package alert

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

// Notice is the kind of an event that has no end, such as a USB device being plugged in. It goes
// to the channels only for the kinds the administrator turned on.
const Notice = "notice"

// NoticeOptions says which one-off events also go to the alert channels.
type NoticeOptions struct {
	USB bool `json:"usb"`
}

// NoticeStore keeps NoticeOptions in notices.json in the data directory.
type NoticeStore struct {
	path string
	mu   sync.Mutex
	cur  NoticeOptions
}

// OpenNotices reads the options from dir ("" keeps them in memory). A damaged file is an error.
func OpenNotices(dir string) (*NoticeStore, error) {
	s := &NoticeStore{}
	if dir == "" {
		return s, nil
	}
	s.path = filepath.Join(dir, "notices.json")
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.cur); err != nil {
		return nil, fmt.Errorf("notices.json is damaged: %w", err)
	}
	return s, nil
}

func (s *NoticeStore) Get() NoticeOptions {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur
}

// Save writes the options through a temporary file, so a crash leaves the old or the new ones.
func (s *NoticeStore) Save(next NoticeOptions) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		raw, _ := json.Marshal(next)
		tmp := s.path + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o600); err != nil {
			return err
		}
		if err := os.Rename(tmp, s.path); err != nil {
			return err
		}
	}
	s.cur = next
	return nil
}

// Announce sends a one-off event to every channel and keeps it in the history. Like an alert it goes
// through the queue, so nobody waits for the channels.
func (m *Manager) Announce(e Event) {
	e.Kind = Notice
	slog.Info("notice", "key", e.Key)
	m.send(e)
}
