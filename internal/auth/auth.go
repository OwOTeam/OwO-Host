// Package auth signs people in with their account on this host and keeps their browser sessions.
// The password check itself belongs to the system (a Verifier); this package decides who may stay.
package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"time"
)

const (
	SessionTTL   = 12 * time.Hour
	ElevatedTTL  = 5 * time.Minute
	RecheckEvery = time.Minute // how soon a removed or locked account loses its sessions
	maxFailures  = 5
	lockout      = time.Minute
	maxPassword  = 512 // longer than any system accepts; refused before it reaches the system
)

var (
	ErrWrongPassword = errors.New("wrong user name or password")
	ErrLocked        = errors.New("too many failed logins")
	ErrNoSession     = errors.New("not signed in")
	ErrNotAllowed    = errors.New("this account may not use the panel")
	ErrUnavailable   = errors.New("the system cannot check passwords now")
	ErrNoAccount     = errors.New("no such account, or it is locked")
)

// Account is a user of this host as the panel sees it.
type Account struct {
	Name   string   `json:"name"`
	Groups []string `json:"groups"`
	// Super is root, a member of sudo or wheel, or of Administrators on Windows: such a user
	// controls the host anyway, so the panel gives them everything.
	Super bool `json:"super"`
}

// Verifier is the host's own account database.
type Verifier interface {
	// Verify checks a password. Any refusal (unknown user, wrong password, locked or expired
	// account, no password set) is ErrWrongPassword, so a guesser learns nothing more.
	Verify(ctx context.Context, name, password string) (Account, error)
	// Lookup reads an account without a password; ErrNoAccount when it is gone or locked.
	Lookup(ctx context.Context, name string) (Account, error)
}

type attempts struct {
	count int
	until time.Time
}

type session struct {
	account  Account
	expiry   time.Time
	elevated time.Time // until when sensitive actions need no password again
}

// Gate holds the sessions. Allow says which accounts may sign in at all.
type Gate struct {
	verify Verifier
	allow  func(Account) bool
	now    func() time.Time

	guess    sync.Mutex // one password check at a time, so guesses cannot run in parallel
	mu       sync.Mutex
	sessions map[string]session
	failed   map[string]attempts // client address
}

func NewGate(v Verifier, allow func(Account) bool) *Gate {
	return &Gate{verify: v, allow: allow, now: time.Now, sessions: map[string]session{}, failed: map[string]attempts{}}
}

// check verifies a password for client and counts failures; the caller holds g.guess.
func (g *Gate) check(ctx context.Context, client, name, password string) (Account, error) {
	g.mu.Lock()
	failure := g.failed[client]
	locked := failure.count >= maxFailures && g.now().Before(failure.until)
	g.mu.Unlock()
	if locked {
		return Account{}, ErrLocked
	}
	var a Account
	err := ErrWrongPassword
	if name != "" && password != "" && len(password) <= maxPassword {
		a, err = g.verify.Verify(ctx, name, password)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if errors.Is(err, ErrWrongPassword) {
		if failure.count >= maxFailures {
			failure = attempts{} // the lockout ran out: count afresh
		}
		g.failed[client] = attempts{failure.count + 1, g.now().Add(lockout)}
		return Account{}, err
	}
	if err != nil {
		return Account{}, err
	}
	delete(g.failed, client)
	return a, nil
}

// current returns the live session for token; the caller holds g.mu.
func (g *Gate) current(token string) (session, bool) {
	s, ok := g.sessions[token]
	return s, ok && g.now().Before(s.expiry)
}

// Login checks the password and returns a new session token for an account that may use the panel.
func (g *Gate) Login(ctx context.Context, client, name, password string) (string, Account, error) {
	g.guess.Lock()
	defer g.guess.Unlock()
	a, err := g.check(ctx, client, name, password)
	if err != nil {
		return "", Account{}, err
	}
	if !g.allow(a) {
		return "", a, ErrNotAllowed
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for token, s := range g.sessions {
		if now.After(s.expiry) {
			delete(g.sessions, token)
		}
	}
	token := rand.Text()
	g.sessions[token] = session{account: a, expiry: now.Add(SessionTTL)}
	return token, a, nil
}

// Session returns the signed-in account for token.
func (g *Gate) Session(token string) (Account, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.current(token)
	return s.account, ok
}

func (g *Gate) Valid(token string) bool {
	_, ok := g.Session(token)
	return ok
}

// Confirm checks the signed-in user's password for one action and grants nothing beyond it: for
// actions that must ask every time. Wrong guesses count towards the same lockout as logins.
func (g *Gate) Confirm(ctx context.Context, token, client, password string) error {
	a, ok := g.Session(token)
	if !ok {
		return ErrNoSession
	}
	g.guess.Lock()
	defer g.guess.Unlock()
	_, err := g.check(ctx, client, a.Name, password)
	return err
}

// Elevate asks the signed-in user for their password again before a sensitive action; it then
// holds for ElevatedTTL.
func (g *Gate) Elevate(ctx context.Context, token, client, password string) error {
	if err := g.Confirm(ctx, token, client, password); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if s, ok := g.current(token); ok {
		s.elevated = g.now().Add(ElevatedTTL)
		g.sessions[token] = s
	}
	return nil
}

// Elevated reports whether the password was entered again within ElevatedTTL.
func (g *Gate) Elevated(token string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.current(token)
	return ok && g.now().Before(s.elevated)
}

func (g *Gate) Logout(token string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.sessions, token)
}

// LogoutAll ends every session, for a change that everyone has to sign in again after.
func (g *Gate) LogoutAll() {
	g.mu.Lock()
	defer g.mu.Unlock()
	clear(g.sessions)
}

// Refresh reads every signed-in account again: sessions of users who were removed, locked or no
// longer allowed end, and the others see their new groups. While the system cannot answer,
// sessions stay as they are.
func (g *Gate) Refresh(ctx context.Context) {
	g.mu.Lock()
	var names []string
	for _, s := range g.sessions {
		if !slices.Contains(names, s.account.Name) {
			names = append(names, s.account.Name)
		}
	}
	g.mu.Unlock()
	for _, name := range names {
		a, err := g.verify.Lookup(ctx, name)
		if err != nil && !errors.Is(err, ErrNoAccount) {
			continue
		}
		keep := err == nil && g.allow(a)
		g.mu.Lock()
		for token, s := range g.sessions {
			if s.account.Name != name {
				continue
			}
			if keep {
				s.account = a
				g.sessions[token] = s
			} else {
				delete(g.sessions, token)
			}
		}
		g.mu.Unlock()
	}
}

// Run refreshes the sessions every RecheckEvery until ctx ends.
func (g *Gate) Run(ctx context.Context) {
	tick := time.NewTicker(RecheckEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			g.Refresh(ctx)
		}
	}
}

// SuperOnly lets in the accounts that control the host anyway; the panel's access list adds others.
func SuperOnly(a Account) bool { return a.Super }
