// Package sshkeys edits this host's authorized_keys and keeps the key pairs the panel uses to sign in
// elsewhere. Unknown lines are kept as they are; every write keeps a backup and replaces the file in
// one step.
package sshkeys

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
)

var (
	ErrInvalidKey = errors.New("not a public key line")
	ErrDuplicate  = errors.New("key already present")
	ErrNoSuchKey  = errors.New("no such key")
	ErrChanged    = errors.New("the file changed since it was read")
)

// editing keeps two changes from reading the same version and writing over each other.
var editing sync.Mutex

// Entry is one key line of authorized_keys.
type Entry struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"` // SHA256:…, as ssh-keygen -l prints it
	Comment     string `json:"comment"`
	Options     string `json:"options,omitempty"` // e.g. from="10.0.0.0/8",no-pty
}

// Authorized is the file and what it held when read. Version changes whenever the file does, so
// two browsers cannot overwrite each other's change.
type Authorized struct {
	Path    string  `json:"path"`
	Exists  bool    `json:"exists"`
	Version string  `json:"version"`
	Entries []Entry `json:"entries"`
	lines   []string
}

// DefaultPath is ~/.ssh/authorized_keys of the user the panel runs as.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".ssh", "authorized_keys"), nil
}

func parseLine(line string) (Entry, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return Entry{}, false
	}
	key, comment, options, _, err := ssh.ParseAuthorizedKey([]byte(trimmed))
	if err != nil {
		return Entry{}, false
	}
	return Entry{Type: key.Type(), Fingerprint: ssh.FingerprintSHA256(key), Comment: comment, Options: strings.Join(options, ",")}, true
}

// ReadAuthorized reads path; a missing file is an empty list.
func ReadAuthorized(path string) (*Authorized, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	sum := sha256.Sum256(data)
	a := &Authorized{Path: path, Exists: err == nil, Version: hex.EncodeToString(sum[:8]), Entries: []Entry{}}
	text := strings.TrimSuffix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if text != "" {
		a.lines = strings.Split(text, "\n")
	}
	for _, line := range a.lines {
		if e, ok := parseLine(line); ok {
			a.Entries = append(a.Entries, e)
		}
	}
	return a, nil
}

// Add appends a public key line, after checking it parses and is not there already.
func Add(path, version, line string) error {
	line = strings.TrimSpace(line)
	if strings.ContainsAny(line, "\r\n") {
		return ErrInvalidKey
	}
	entry, ok := parseLine(line)
	if !ok {
		return ErrInvalidKey
	}
	editing.Lock()
	defer editing.Unlock()
	a, err := current(path, version)
	if err != nil {
		return err
	}
	for _, e := range a.Entries {
		if e.Fingerprint == entry.Fingerprint {
			return ErrDuplicate
		}
	}
	return write(path, append(a.lines, line), a.Exists)
}

// Remove deletes every line holding the key with this fingerprint.
func Remove(path, version, fingerprint string) error {
	editing.Lock()
	defer editing.Unlock()
	a, err := current(path, version)
	if err != nil {
		return err
	}
	var kept []string
	for _, line := range a.lines {
		if e, ok := parseLine(line); ok && e.Fingerprint == fingerprint {
			continue
		}
		kept = append(kept, line)
	}
	if len(kept) == len(a.lines) {
		return ErrNoSuchKey
	}
	return write(path, kept, true)
}

func current(path, version string) (*Authorized, error) {
	a, err := ReadAuthorized(path)
	if err != nil {
		return nil, err
	}
	if a.Version != version {
		return nil, ErrChanged
	}
	return a, nil
}

// write keeps the old file as authorized_keys.owohost.bak, then swaps in the new one. sshd refuses
// keys in a file or folder others can write, so both are made private to their owner.
func write(path string, lines []string, existed bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	os.Chmod(dir, 0o700)
	if existed {
		old, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.WriteFile(path+".owohost.bak", old, 0o600); err != nil {
			return err
		}
	}
	var body bytes.Buffer
	for _, line := range lines {
		body.WriteString(line)
		body.WriteByte('\n')
	}
	temp, err := os.CreateTemp(dir, ".authorized_keys.*.tmp") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(body.Bytes()); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
