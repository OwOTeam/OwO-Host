// Package journal keeps a record of who did what: power operations, machine changes, images and logins.
package journal

import (
	"bufio"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	keep    = 500
	maxFile = 1 << 20
)

// Entry never holds passwords, sessions or vmrest credentials.
type Entry struct {
	At     time.Time `json:"at"`
	Client string    `json:"client"`
	User   string    `json:"user,omitempty"` // the signed-in account that did it; empty for the panel's own work
	Kind   string    `json:"kind"`           // "power", "vm", "image", "update", "login", "settings", "terminal", "keys", "network", "forward", "ddns", "group", "admin" or "device"
	VMID   string    `json:"vmId,omitempty"`
	VM     string    `json:"vm,omitempty"`
	Action string    `json:"action,omitempty"`
	Detail string    `json:"detail,omitempty"` // what the action touched: a snapshot or image name, a summary of edits
	Result string    `json:"result"`           // "ok" or an error code
}

type Journal struct {
	mu      sync.Mutex
	path    string // empty keeps entries in memory only
	entries []Entry
	size    int64
}

// Open loads the recent entries from dir. An empty dir keeps the journal in memory.
func Open(dir string) *Journal {
	j := &Journal{}
	if dir == "" {
		return j
	}
	j.path = filepath.Join(dir, "operations.jsonl")
	file, err := os.Open(j.path)
	if err != nil {
		return j
	}
	defer file.Close()
	scan := bufio.NewScanner(file)
	for scan.Scan() {
		var e Entry
		if json.Unmarshal(scan.Bytes(), &e) == nil {
			j.entries = append(j.entries, e)
		}
	}
	if info, err := file.Stat(); err == nil {
		j.size = info.Size()
	}
	j.trim()
	return j
}

func (j *Journal) trim() {
	if len(j.entries) > keep {
		j.entries = append([]Entry(nil), j.entries[len(j.entries)-keep:]...)
	}
}

// Add records one entry. A nil journal ignores it, so callers need no checks.
func (j *Journal) Add(e Entry) {
	if j == nil {
		return
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	e.At = e.At.UTC()
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries = append(j.entries, e)
	j.trim()
	if j.path == "" {
		return
	}
	if err := j.write(e); err != nil {
		slog.Error("journal write", "error", err)
	}
}

func (j *Journal) write(e Entry) error {
	if j.size >= maxFile {
		if err := os.Rename(j.path, filepath.Join(filepath.Dir(j.path), "operations.1.jsonl")); err != nil {
			return err
		}
		j.size = 0
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	// A first run has no data directory yet.
	if err := os.MkdirAll(filepath.Dir(j.path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(j.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	n, err := file.Write(append(line, '\n'))
	j.size += int64(n)
	return err
}

// Recent returns up to limit entries, newest first. A vm other than "" keeps only that machine.
func (j *Journal) Recent(vm string, limit int) []Entry {
	out := []Entry{}
	if j == nil {
		return out
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	for i := len(j.entries) - 1; i >= 0 && len(out) < limit; i-- {
		if vm == "" || j.entries[i].VMID == vm {
			out = append(out, j.entries[i])
		}
	}
	return out
}
