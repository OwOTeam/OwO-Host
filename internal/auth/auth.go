// Package auth holds the single administrator password and its browser sessions.
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	SessionTTL  = 12 * time.Hour
	MinPassword = 10
	iterations  = 600_000
	maxFailures = 5
	lockout     = time.Minute
)

var (
	ErrWrongPassword = errors.New("wrong password")
	ErrLocked        = errors.New("too many failed logins")
)

func Hash(password string) (string, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, sha256.Size)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", iterations, enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

type attempts struct {
	count int
	until time.Time
}

type Gate struct {
	rounds    int
	salt, key []byte
	now       func() time.Time

	mu       sync.Mutex
	sessions map[string]time.Time // token -> expiry
	failed   map[string]attempts  // client address
}

func NewGate(encoded string) (*Gate, error) {
	invalid := errors.New("invalid password file")
	parts := strings.Split(strings.TrimSpace(encoded), "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return nil, invalid
	}
	rounds, err := strconv.Atoi(parts[1])
	if err != nil || rounds < 1 {
		return nil, invalid
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(parts[2])
	key, keyErr := base64.RawStdEncoding.DecodeString(parts[3])
	if saltErr != nil || keyErr != nil || len(key) != sha256.Size {
		return nil, invalid
	}
	return &Gate{rounds: rounds, salt: salt, key: key, now: time.Now, sessions: map[string]time.Time{}, failed: map[string]attempts{}}, nil
}

// Login returns a new session token. Hashing runs under the lock, so guesses are served one at a time.
func (g *Gate) Login(client, password string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	failure := g.failed[client]
	if failure.count >= maxFailures {
		if now.Before(failure.until) {
			return "", ErrLocked
		}
		failure = attempts{}
	}
	key, err := pbkdf2.Key(sha256.New, password, g.salt, g.rounds, sha256.Size)
	if err != nil {
		return "", err
	}
	if subtle.ConstantTimeCompare(key, g.key) != 1 {
		g.failed[client] = attempts{failure.count + 1, now.Add(lockout)}
		return "", ErrWrongPassword
	}
	delete(g.failed, client)
	for token, expiry := range g.sessions {
		if now.After(expiry) {
			delete(g.sessions, token)
		}
	}
	token := rand.Text()
	g.sessions[token] = now.Add(SessionTTL)
	return token, nil
}

func (g *Gate) Valid(token string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	expiry, ok := g.sessions[token]
	return ok && g.now().Before(expiry)
}

func (g *Gate) Logout(token string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.sessions, token)
}
