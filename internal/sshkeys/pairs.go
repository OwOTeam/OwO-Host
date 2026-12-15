package sshkeys

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"

	"owohost/internal/secret"
)

var (
	ErrInvalidName = errors.New("invalid key name")
	ErrKind        = errors.New("unknown key type")
)

// Pair is a key pair the panel keeps. The private half never leaves except once, right after it
// is made, when the administrator asks to download it.
type Pair struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Type        string    `json:"type"`
	PublicKey   string    `json:"publicKey"` // an authorized_keys line
	Fingerprint string    `json:"fingerprint"`
	Created     time.Time `json:"created"`
}

type stored struct {
	Pair
	Protection string `json:"protection"` // how secret.Protect stored it
	Private    []byte `json:"private"`
}

// Store keeps key pairs as one file each in dir, readable by the panel's user only.
type Store struct {
	dir string
	mu  sync.Mutex
}

func OpenStore(dataDir string) *Store { return &Store{dir: filepath.Join(dataDir, "keys")} }

// ValidName allows a short label that is safe as the key's comment.
func ValidName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 60 || strings.TrimSpace(name) != name {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) })
}

// Generate makes a key pair of kind "ed25519" or "rsa" (4096 bits) and keeps it. With download set
// it also returns the private key in OpenSSH format, encrypted when passphrase is not empty.
func (s *Store) Generate(name, kind string, download bool, passphrase string) (Pair, []byte, error) {
	if !ValidName(name) {
		return Pair{}, nil, ErrInvalidName
	}
	var private crypto.PrivateKey
	switch kind {
	case "ed25519":
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return Pair{}, nil, err
		}
		private = key
	case "rsa":
		key, err := rsa.GenerateKey(rand.Reader, 4096)
		if err != nil {
			return Pair{}, nil, err
		}
		private = key
	default:
		return Pair{}, nil, ErrKind
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		return Pair{}, nil, err
	}
	block, err := ssh.MarshalPrivateKey(private, name)
	if err != nil {
		return Pair{}, nil, err
	}
	blob, protection, err := secret.Protect(pem.EncodeToMemory(block))
	if err != nil {
		return Pair{}, nil, err
	}
	public := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + " " + name
	p := Pair{ID: rand.Text()[:16], Name: name, Type: signer.PublicKey().Type(), PublicKey: public, Fingerprint: ssh.FingerprintSHA256(signer.PublicKey()), Created: time.Now().UTC()}
	var export []byte
	if download {
		if passphrase != "" {
			block, err = ssh.MarshalPrivateKeyWithPassphrase(private, name, []byte(passphrase))
			if err != nil {
				return Pair{}, nil, err
			}
		}
		export = pem.EncodeToMemory(block)
	}
	data, err := json.Marshal(stored{Pair: p, Protection: protection, Private: blob})
	if err != nil {
		return Pair{}, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return Pair{}, nil, err
	}
	if err := os.WriteFile(s.path(p.ID), data, 0o600); err != nil {
		return Pair{}, nil, err
	}
	return p, export, nil
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+".json") }

func (s *Store) read(id string) (stored, error) {
	if !validID(id) {
		return stored{}, ErrNoSuchKey
	}
	data, err := os.ReadFile(s.path(id))
	if errors.Is(err, os.ErrNotExist) {
		return stored{}, ErrNoSuchKey
	}
	if err != nil {
		return stored{}, err
	}
	var k stored
	if err := json.Unmarshal(data, &k); err != nil {
		return stored{}, err
	}
	return k, nil
}

// IDs come from rand.Text: base32 capitals and digits.
func validID(id string) bool {
	return len(id) == 16 && !strings.ContainsFunc(id, func(r rune) bool { return !(r >= 'A' && r <= 'Z' || r >= '2' && r <= '7') })
}

// List returns the pairs, newest first.
func (s *Store) List() ([]Pair, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Pair{}, nil
	}
	if err != nil {
		return nil, err
	}
	pairs := []Pair{}
	for _, n := range names {
		if id, ok := strings.CutSuffix(n.Name(), ".json"); ok {
			if k, err := s.read(id); err == nil {
				pairs = append(pairs, k.Pair)
			}
		}
	}
	slices.SortFunc(pairs, func(a, b Pair) int { return b.Created.Compare(a.Created) })
	return pairs, nil
}

// Get returns one pair without its private half.
func (s *Store) Get(id string) (Pair, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.read(id)
	return k.Pair, err
}

// Signer unlocks a pair for signing in to another host.
func (s *Store) Signer(id string) (ssh.Signer, error) {
	s.mu.Lock()
	k, err := s.read(id)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	plain, err := secret.Unprotect(k.Private, k.Protection)
	if err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(plain)
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.read(id); err != nil {
		return err
	}
	return os.Remove(s.path(id))
}
