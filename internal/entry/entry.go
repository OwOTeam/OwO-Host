// Package entry keeps the panel's login entry: a secret first path, such as /k3f9x2ab, that a
// browser must open once before the panel shows itself. Everything else answers 404, so a scan
// of the network does not find the panel. It hides the panel; the login still protects it.
package entry

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// FileName is where the entry lives in the data directory; owohostctl reads and writes it too.
const FileName = "entry.json"

// File is the stored entry. Key signs the browser's entry cookie, so the cookie does not reveal
// the path and stops working when the path changes.
type File struct {
	Path string `json:"path"`
	Key  string `json:"key"`
}

var (
	ErrInvalid = errors.New("the entry must be 6 to 64 letters, digits, - or _")
	ErrTaken   = errors.New("the entry is one of the panel's own paths")
	valid      = regexp.MustCompile(`^[A-Za-z0-9_-]{6,64}$`)
)

// Reserved are first path segments the panel uses itself; an entry cannot be one of them.
var Reserved = []string{"api", "assets", "vms", "images", "networks", "devices", "operations", "alerts", "settings", "cli",
	"terminal", "connections", "update", "accounts", "ssh-certs", "wireguard", "dns", "firewall", "forwards", "ddns", "health",
	"processes", "access", "lighting", "cleanup", "schedules", "logs", "peers", "peer", "backups", "index.html", "favicon.svg", "logo.svg"}

// Check says whether path can be an entry.
func Check(path string) error {
	if !valid.MatchString(path) {
		return ErrInvalid
	}
	if slices.Contains(Reserved, strings.ToLower(path)) {
		return ErrTaken
	}
	return nil
}

// Random makes a new entry: ten characters from 36, about 52 bits, too many to guess by scanning.
func Random() string {
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 10)
	rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b)
}

func newKey() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Read loads the entry from dir. A missing file is os.ErrNotExist.
func Read(dir string) (File, error) {
	raw, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		return File{}, err
	}
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return File{}, fmt.Errorf("%s is damaged: %w", FileName, err)
	}
	// A page may have taken the name since the entry was chosen; it still works as before.
	if f.Path != "" && !valid.MatchString(f.Path) {
		return File{}, fmt.Errorf("%s: %w", FileName, ErrInvalid)
	}
	return f, nil
}

// Write stores the entry through a temporary file. A new key comes with every new path. owohostctl
// calls it as root in a folder where the panel's user may put anything, so the temporary file is
// always a new one, and it gets its owner through the open file, never by name.
func Write(dir, path string) (File, error) {
	if err := Check(path); err != nil {
		return File{}, err
	}
	f := File{Path: path, Key: newKey()}
	raw, _ := json.Marshal(f)
	// The first start may come before anything else made the data directory.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return File{}, err
	}
	tmp, err := os.CreateTemp(dir, FileName+".*.tmp") // created 0600
	if err != nil {
		return File{}, err
	}
	defer os.Remove(tmp.Name()) // gone already when all went well
	_, err = tmp.Write(raw)
	if err == nil {
		err = ownerOf(dir, tmp)
	}
	if closed := tmp.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return File{}, err
	}
	return f, os.Rename(tmp.Name(), filepath.Join(dir, FileName))
}

// Gate checks requests against the entry. An empty path turns it off (development and tests).
type Gate struct {
	dir string
	mu  sync.Mutex
	cur File
}

// Open reads the entry from dir, making a random one the first time.
func Open(dir string) (*Gate, error) {
	f, err := Read(dir)
	if errors.Is(err, os.ErrNotExist) {
		f, err = Write(dir, Random())
	}
	if err != nil {
		return nil, err
	}
	return &Gate{dir: dir, cur: f}, nil
}

// Path is the current entry, "" when it is off.
func (g *Gate) Path() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cur.Path
}

// Change stores a new entry; browsers that came through the old one must use the new one.
func (g *Gate) Change(path string) error {
	f, err := Write(g.dir, path)
	if err != nil {
		return err
	}
	g.mu.Lock()
	g.cur = f
	g.mu.Unlock()
	return nil
}

// Token is the value of the cookie a browser gets at the entry.
func (g *Gate) Token() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	mac := hmac.New(sha256.New, []byte(g.cur.Key))
	mac.Write([]byte(g.cur.Path))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Passed says whether a browser with this cookie value came through the current entry.
func (g *Gate) Passed(cookie string) bool {
	return g.Path() == "" || hmac.Equal([]byte(cookie), []byte(g.Token()))
}

// IsEntry says whether a request path is the entry, with or without a trailing slash.
func (g *Gate) IsEntry(path string) bool {
	p := g.Path()
	return p != "" && strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/") == p
}

// Off is a gate that lets everything through, for tests and tools that start their own panel.
func Off() *Gate { return &Gate{} }
