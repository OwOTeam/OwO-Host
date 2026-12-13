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
	ElevatedTTL = 5 * time.Minute
	MinPassword = 10
	iterations  = 600_000
	maxFailures = 5
	lockout     = time.Minute
)

var (
	ErrWrongPassword = errors.New("wrong password")
	ErrLocked        = errors.New("too many failed logins")
	ErrNoSession     = errors.New("not signed in")
	ErrShortPassword = errors.New("password too short")
	ErrSamePassword  = errors.New("new password equals the old one")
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

type session struct {
	expiry   time.Time
	elevated time.Time // until when sensitive actions need no password again
}

type Gate struct {
	now func() time.Time

	mu        sync.Mutex
	rounds    int
	salt, key []byte
	sessions  map[string]session
	failed    map[string]attempts // client address
}

func parse(encoded string) (rounds int, salt, key []byte, err error) {
	invalid := errors.New("invalid password file")
	parts := strings.Split(strings.TrimSpace(encoded), "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return 0, nil, nil, invalid
	}
	rounds, err = strconv.Atoi(parts[1])
	if err != nil || rounds < 1 {
		return 0, nil, nil, invalid
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(parts[2])
	key, keyErr := base64.RawStdEncoding.DecodeString(parts[3])
	if saltErr != nil || keyErr != nil || len(key) != sha256.Size {
		return 0, nil, nil, invalid
	}
	return rounds, salt, key, nil
}

func NewGate(encoded string) (*Gate, error) {
	rounds, salt, key, err := parse(encoded)
	if err != nil {
		return nil, err
	}
	return &Gate{rounds: rounds, salt: salt, key: key, now: time.Now, sessions: map[string]session{}, failed: map[string]attempts{}}, nil
}

// check verifies password for client and counts failures. The caller holds g.mu, so guesses are
// served one at a time.
func (g *Gate) check(client, password string) error {
	now := g.now()
	failure := g.failed[client]
	if failure.count >= maxFailures {
		if now.Before(failure.until) {
			return ErrLocked
		}
		failure = attempts{}
	}
	key, err := pbkdf2.Key(sha256.New, password, g.salt, g.rounds, sha256.Size)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(key, g.key) != 1 {
		g.failed[client] = attempts{failure.count + 1, now.Add(lockout)}
		return ErrWrongPassword
	}
	delete(g.failed, client)
	return nil
}

// current returns the live session for token; the caller holds g.mu.
func (g *Gate) current(token string) (session, bool) {
	s, ok := g.sessions[token]
	return s, ok && g.now().Before(s.expiry)
}

// Login returns a new session token.
func (g *Gate) Login(client, password string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.check(client, password); err != nil {
		return "", err
	}
	now := g.now()
	for token, s := range g.sessions {
		if now.After(s.expiry) {
			delete(g.sessions, token)
		}
	}
	token := rand.Text()
	g.sessions[token] = session{expiry: now.Add(SessionTTL)}
	return token, nil
}

func (g *Gate) Valid(token string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, ok := g.current(token)
	return ok
}

// Elevate asks for the password again before a sensitive action; it then holds for ElevatedTTL.
// Wrong guesses count towards the same lockout as logins.
func (g *Gate) Elevate(token, client, password string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.current(token)
	if !ok {
		return ErrNoSession
	}
	if err := g.check(client, password); err != nil {
		return err
	}
	s.elevated = g.now().Add(ElevatedTTL)
	g.sessions[token] = s
	return nil
}

// Elevated reports whether the password was entered again within ElevatedTTL.
func (g *Gate) Elevated(token string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.current(token)
	return ok && g.now().Before(s.elevated)
}

// ChangePassword replaces the password once current is right. save stores the new hash first, so
// a failed write changes nothing. Every other session ends; this one stays signed in.
func (g *Gate) ChangePassword(token, client, current, next string, save func(encoded string) error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.current(token); !ok {
		return ErrNoSession
	}
	if err := g.check(client, current); err != nil {
		return err
	}
	if len([]rune(next)) < MinPassword {
		return ErrShortPassword
	}
	if next == current {
		return ErrSamePassword
	}
	encoded, err := Hash(next)
	if err != nil {
		return err
	}
	rounds, salt, key, err := parse(encoded)
	if err != nil {
		return err
	}
	if err := save(encoded); err != nil {
		return err
	}
	g.rounds, g.salt, g.key = rounds, salt, key
	for other := range g.sessions {
		if other != token {
			delete(g.sessions, other)
		}
	}
	return nil
}

func (g *Gate) Logout(token string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.sessions, token)
}
