// Package auth signs people in with their account on this host and keeps their browser sessions.
// The password check itself belongs to the system (a Verifier); this package decides who may stay.
package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"time"

	"owohost/internal/turns"
)

const (
	SessionTTL   = 12 * time.Hour
	ElevatedTTL  = 5 * time.Minute
	RecheckEvery = 15 * time.Second // how soon a removed or locked account, or one with a new password, loses its sessions
	maxFailures  = 5
	lockout      = time.Minute
	maxPassword  = 512 // longer than any system accepts; refused before it reaches the system
	// refusalTime is longer than a system needs to check a password.
	refusalTime = time.Second
)

var (
	ErrWrongPassword = errors.New("wrong user name or password")
	ErrLocked        = errors.New("too many failed logins")
	ErrStillLocked   = fmt.Errorf("%w; already told", ErrLocked) // every refusal of a lockout after the first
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
	// Mark changes when the account's password does; "" when the system does not say. It stays in
	// this process: not in an answer, not in a log.
	Mark string `json:"-"`
}

// Verifier is the host's own account database.
type Verifier interface {
	// Verify checks a password. Any refusal (unknown user, wrong password, locked or expired
	// account, no password set) is ErrWrongPassword, so a guesser learns nothing more.
	Verify(ctx context.Context, name, password string) (Account, error)
	// Lookup reads an account without a password; ErrNoAccount when it is gone or locked.
	Lookup(ctx context.Context, name string) (Account, error)
}

// failure is one wrong password.
type failure struct {
	name string // the account it was for
	at   time.Time
}

// attempts are the recent failures of one client address.
type attempts struct {
	failures []failure
	told     bool // its lockout was reported once
}

type session struct {
	account  Account
	client   string // the address that signed in, see origin
	expiry   time.Time
	elevated time.Time // until when sensitive actions need no password again
}

// Gate holds the sessions. Allow says which accounts may sign in at all.
type Gate struct {
	verify Verifier
	allow  func(Account) bool
	now    func() time.Time
	// Refusal is how long a refused password takes at least, whether or not the account exists: a
	// quicker answer would tell. Tests set it to 0.
	Refusal time.Duration

	guess    turns.Turns // one password check at a time for each origin, so its guesses cannot run in parallel
	mu       sync.Mutex
	sessions map[string]session
	failed   map[string]attempts // by origin
}

func NewGate(v Verifier, allow func(Account) bool) *Gate {
	return &Gate{verify: v, allow: allow, now: time.Now, Refusal: refusalTime, sessions: map[string]session{}, failed: map[string]attempts{}}
}

// origin is the client address sessions and failures belong to. This machine counts as one address,
// whether the browser reaches it over IPv4 or IPv6.
func origin(client string) string {
	ip, err := netip.ParseAddr(client)
	switch {
	case err != nil:
		return client
	case ip.Unmap().IsLoopback():
		return "loopback"
	}
	return ip.Unmap().String()
}

// check verifies a password for client and counts failures. Clients elsewhere do not wait for it.
func (g *Gate) check(ctx context.Context, client, name, password string) (Account, error) {
	client = origin(client)
	done, err := g.guess.Take(ctx, client)
	if err != nil {
		return Account{}, errors.Join(ErrUnavailable, err)
	}
	defer done()
	if err := g.locked(client); err != nil {
		return Account{}, err
	}
	start := time.Now()
	a, err := g.verified(ctx, client, name, password)
	if errors.Is(err, ErrWrongPassword) {
		time.Sleep(g.Refusal - time.Since(start))
	}
	return a, err
}

// verified asks the system and notes the outcome; the caller has the client's turn.
func (g *Gate) verified(ctx context.Context, client, name, password string) (Account, error) {
	var a Account
	err := ErrWrongPassword
	if name != "" && password != "" && len(password) <= maxPassword {
		a, err = g.verify.Verify(ctx, name, password)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case errors.Is(err, ErrWrongPassword):
		g.failed[client] = attempts{failures: append(g.failed[client].failures, failure{name, g.now()})}
		return Account{}, err
	case err != nil:
		return Account{}, err
	}
	// Only this account's own failures: a guesser must not clear the others by signing in as themselves.
	g.forget(client, func(f failure) bool { return f.name == name })
	return a, nil
}

// locked refuses a client with maxFailures within the lockout time, until that time has passed
// since the last one.
func (g *Gate) locked(client string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	old := func(f failure) bool { return g.now().Sub(f.at) >= lockout }
	maps.DeleteFunc(g.failed, func(_ string, a attempts) bool { return old(a.failures[len(a.failures)-1]) })
	a := g.failed[client]
	if len(a.failures) < maxFailures {
		g.forget(client, old)
		return nil
	}
	if a.told {
		return ErrStillLocked
	}
	a.told = true
	g.failed[client] = a
	return ErrLocked
}

// forget drops a client's failures that match; the caller holds g.mu.
func (g *Gate) forget(client string, match func(failure) bool) {
	left := slices.DeleteFunc(g.failed[client].failures, match)
	if len(left) == 0 {
		delete(g.failed, client)
		return
	}
	g.failed[client] = attempts{failures: left}
}

// current returns the live session for token; the caller holds g.mu.
func (g *Gate) current(token string) (session, bool) {
	s, ok := g.sessions[token]
	return s, ok && g.now().Before(s.expiry)
}

// Login checks the password and returns a new session token for an account that may use the panel.
func (g *Gate) Login(ctx context.Context, client, name, password string) (string, Account, error) {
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
	g.sessions[token] = session{account: a, client: origin(client), expiry: now.Add(SessionTTL)}
	return token, a, nil
}

// Session returns the signed-in account for a request from client. A session belongs to the address
// that signed in: browsers send cookies to every port of a host, so another service there can see
// the token. From anywhere else it counts as signed out, and the session itself goes on.
func (g *Gate) Session(token, client string) (Account, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.current(token)
	if !ok || s.client != origin(client) {
		return Account{}, false
	}
	return s.account, true
}

// Owner is the account of a session that is still signed in, for what it opened earlier.
func (g *Gate) Owner(token string) (Account, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.current(token)
	return s.account, ok
}

// Confirm checks the signed-in user's password for one action and grants nothing beyond it: for
// actions that must ask every time. Wrong guesses count towards the same lockout as logins.
func (g *Gate) Confirm(ctx context.Context, token, client, password string) error {
	a, ok := g.Session(token, client)
	if !ok {
		return ErrNoSession
	}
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

// passwordChanged says whether now is the account after a new password. Without a mark on both sides,
// as from an older helper, nothing is known and the session goes on.
func passwordChanged(then, now Account) bool {
	return then.Mark != "" && now.Mark != "" && then.Mark != now.Mark
}

// Refresh reads every signed-in account again: sessions of users who were removed, locked or no
// longer allowed end, and those from before a password change; the others see their new groups. While the system cannot answer,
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
			if keep && !passwordChanged(s.account, a) {
				if a.Mark == "" {
					a.Mark = s.account.Mark
				}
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
