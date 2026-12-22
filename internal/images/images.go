// Package images keeps the installer ISOs that new and existing machines can mount, in one directory.
package images

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrName     = errors.New("invalid image name")
	ErrExists   = errors.New("image already exists")
	ErrNotFound = errors.New("image not found")
	ErrTooLarge = errors.New("image is too large")
)

type Image struct {
	Name     string
	Size     int64
	Modified time.Time
}

type Store struct{ dir string }

// An upload has such a name until it is complete.
const partPrefix, partSuffix = ".upload-", ".part"

// Open creates the directory when it is missing, and removes uploads that a stop of the panel cut off.
func Open(dir string) (*Store, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), partPrefix) && strings.HasSuffix(e.Name(), partSuffix) {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return &Store{dir}, nil
}

func (s *Store) Dir() string { return s.dir }

// ValidName allows only plain .iso file names, so a name can never leave the directory or break a .vmx line.
func ValidName(name string) bool {
	if !strings.HasSuffix(strings.ToLower(name), ".iso") || utf8.RuneCountInString(name) > 120 || len(name) > 240 {
		return false
	}
	if strings.TrimSpace(name) != name || strings.HasPrefix(name, ".") || strings.Contains(name, "..") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return false
		}
	}
	return true
}

// Path returns the file of an existing image.
func (s *Store) Path(name string) (string, error) {
	if !ValidName(name) {
		return "", ErrName
	}
	path := filepath.Join(s.dir, name)
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return "", ErrNotFound
	}
	return path, nil
}

// List skips unfinished uploads and anything that is not a regular .iso file.
func (s *Store) List() ([]Image, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	out := []Image{}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || !ValidName(e.Name()) {
			continue
		}
		out = append(out, Image{e.Name(), info.Size(), info.ModTime().UTC()})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// Save writes r to a temporary file first, so a broken upload never shows up as an image.
func (s *Store) Save(name string, r io.Reader, max int64) error {
	if !ValidName(name) {
		return ErrName
	}
	final := filepath.Join(s.dir, name)
	if _, err := os.Lstat(final); err == nil {
		return ErrExists
	}
	token := make([]byte, 6)
	if _, err := rand.Read(token); err != nil {
		return err
	}
	part := filepath.Join(s.dir, partPrefix+hex.EncodeToString(token)+partSuffix)
	file, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	n, err := io.Copy(file, io.LimitReader(r, max+1))
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil && n > max {
		err = ErrTooLarge
	}
	if err == nil && n == 0 {
		err = ErrName
	}
	if err == nil {
		err = os.Rename(part, final)
	}
	if err != nil {
		os.Remove(part)
	}
	return err
}

func (s *Store) Remove(name string) error {
	path, err := s.Path(name)
	if err != nil {
		return err
	}
	return os.Remove(path)
}
