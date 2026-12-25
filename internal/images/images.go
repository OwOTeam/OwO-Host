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
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrName     = errors.New("invalid image name")
	ErrExists   = errors.New("image already exists")
	ErrNotFound = errors.New("image not found")
	ErrTooLarge = errors.New("image is too large")
	ErrBusy     = errors.New("too many uploads at the same time")
	ErrNoSpace  = errors.New("not enough free space for the image")
)

type Image struct {
	Name     string
	Size     int64
	Modified time.Time
}

type Store struct {
	dir string

	mu      sync.Mutex
	uploads map[*atomic.Int64]struct{} // running ones, by the bytes that are still to come
}

const maxUploads = 3 // at the same time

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
	return &Store{dir: dir, uploads: map[*atomic.Int64]struct{}{}}, nil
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

// target is where a new image goes.
func (s *Store) target(name string) (string, error) {
	if !ValidName(name) {
		return "", ErrName
	}
	path := filepath.Join(s.dir, name)
	if _, err := os.Lstat(path); err == nil {
		return "", ErrExists
	}
	return path, nil
}

// Upload saves the size bytes of r, unless too many uploads run or the volume lacks the room for
// this one and what the others still bring. free says how much is left, and false if unknown.
func (s *Store) Upload(name string, r io.Reader, size, max int64, free func() (uint64, bool)) error {
	if _, err := s.target(name); err != nil {
		return err
	}
	left := new(atomic.Int64)
	left.Store(size)
	if err := s.begin(left, free); err != nil {
		return err
	}
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.uploads, left)
	}()
	return s.Save(name, countdown{r, left}, max)
}

func (s *Store) begin(left *atomic.Int64, free func() (uint64, bool)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.uploads) >= maxUploads {
		return ErrBusy
	}
	need := left.Load()
	for other := range s.uploads {
		need += other.Load()
	}
	if room, known := free(); known && room < uint64(need) {
		return ErrNoSpace
	}
	s.uploads[left] = struct{}{}
	return nil
}

type countdown struct {
	io.Reader
	left *atomic.Int64
}

func (c countdown) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.left.Add(-int64(n))
	return n, err
}

// Save writes r to a temporary file first, so a broken upload never shows up as an image.
func (s *Store) Save(name string, r io.Reader, max int64) error {
	final, err := s.target(name)
	if err != nil {
		return err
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
