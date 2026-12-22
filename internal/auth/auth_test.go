package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// accounts stands in for the host: name → password and account. A missing password means locked.
type accounts struct {
	mu    sync.Mutex
	users map[string]struct {
		password string
		account  Account
	}
	down  bool
	calls int
}

func (h *accounts) set(name, password string, groups ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	super := name == "root"
	for _, g := range groups {
		super = super || g == "sudo"
	}
	h.users[name] = struct {
		password string
		account  Account
	}{password, Account{Name: name, Groups: groups, Super: super}}
}

func (h *accounts) Verify(_ context.Context, name, password string) (Account, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls++
	if h.down {
		return Account{}, ErrUnavailable
	}
	u, ok := h.users[name]
	if !ok || u.password == "" || u.password != password {
		return Account{}, ErrWrongPassword
	}
	return u.account, nil
}

func (h *accounts) Lookup(_ context.Context, name string) (Account, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.down {
		return Account{}, ErrUnavailable
	}
	u, ok := h.users[name]
	if !ok || u.password == "" {
		return Account{}, ErrNoAccount
	}
	return u.account, nil
}

func newHost() *accounts {
	h := &accounts{users: map[string]struct {
		password string
		account  Account
	}{}}
	h.set("root", "root secret")
	h.set("alice", "alice secret", "alice", "sudo")
	h.set("bob", "bob secret", "bob")
	return h
}

var ctx = context.Background()

func valid(g *Gate, token string) bool {
	_, ok := g.Owner(token)
	return ok
}

func TestOnlyAllowedAccountsSignIn(t *testing.T) {
	h := newHost()
	g := NewGate(h, SuperOnly)
	token, a, err := g.Login(ctx, "10.0.0.2", "alice", "alice secret")
	if err != nil || !a.Super || token == "" {
		t.Fatalf("%v %+v", err, a)
	}
	if got, ok := g.Session(token, "10.0.0.2"); !ok || got.Name != "alice" {
		t.Fatalf("%+v %v", got, ok)
	}
	if _, _, err := g.Login(ctx, "10.0.0.2", "root", "root secret"); err != nil {
		t.Fatal("root with a password signs in:", err)
	}
	if _, _, err := g.Login(ctx, "10.0.0.2", "bob", "bob secret"); !errors.Is(err, ErrNotAllowed) {
		t.Fatal("an ordinary user without a grant:", err)
	}
	h.set("root", "") // a root without a password, as on Ubuntu
	if _, _, err := g.Login(ctx, "10.0.0.2", "root", ""); !errors.Is(err, ErrWrongPassword) {
		t.Fatal(err)
	}
}

func TestGuessesAreLockedOutPerClient(t *testing.T) {
	h := newHost()
	g := NewGate(h, SuperOnly)
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }
	for i := 0; i < maxFailures; i++ {
		if _, _, err := g.Login(ctx, "10.0.0.9", "alice", "guess"); !errors.Is(err, ErrWrongPassword) {
			t.Fatal(err)
		}
	}
	calls := h.calls
	if _, _, err := g.Login(ctx, "10.0.0.9", "alice", "alice secret"); !errors.Is(err, ErrLocked) || h.calls != calls {
		t.Fatal("a locked client still reaches the system:", err)
	}
	if _, _, err := g.Login(ctx, "10.0.0.8", "alice", "alice secret"); err != nil {
		t.Fatal("another client is not locked out:", err)
	}
	// Unknown users, empty and absurdly long passwords count as wrong too, without telling which.
	for _, try := range [][2]string{{"nobody", "x"}, {"alice", ""}, {"alice", strings.Repeat("x", maxPassword+1)}} {
		if _, _, err := g.Login(ctx, "10.0.0.7", try[0], try[1]); !errors.Is(err, ErrWrongPassword) {
			t.Fatal(try, err)
		}
	}
	now = now.Add(lockout + time.Second)
	if _, _, err := g.Login(ctx, "10.0.0.9", "alice", "alice secret"); err != nil {
		t.Fatal("the lockout ends:", err)
	}
	h.down = true
	if _, _, err := g.Login(ctx, "10.0.0.6", "alice", "alice secret"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if len(g.failed["10.0.0.6"].failures) != 0 {
		t.Fatal("an unreachable system counts as a wrong guess")
	}
}

func TestElevateAsksTheSignedInUser(t *testing.T) {
	h := newHost()
	g := NewGate(h, SuperOnly)
	token, _, _ := g.Login(ctx, "c", "alice", "alice secret")
	if err := g.Elevate(ctx, token, "c", "root secret"); !errors.Is(err, ErrWrongPassword) || g.Elevated(token) {
		t.Fatal("another user's password elevates:", err)
	}
	if err := g.Elevate(ctx, token, "c", "alice secret"); err != nil || !g.Elevated(token) {
		t.Fatal(err)
	}
	if err := g.Elevate(ctx, "nope", "c", "alice secret"); !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}
}

func TestRefreshEndsSessionsOfRemovedOrDemotedUsers(t *testing.T) {
	h := newHost()
	g := NewGate(h, SuperOnly)
	alice, _, _ := g.Login(ctx, "c", "alice", "alice secret")
	root, _, _ := g.Login(ctx, "c", "root", "root secret")
	h.down = true
	g.Refresh(ctx)
	if !valid(g, alice) {
		t.Fatal("a system that cannot answer ends sessions")
	}
	h.down = false
	h.set("alice", "alice secret", "alice") // taken out of sudo
	g.Refresh(ctx)
	if valid(g, alice) || !valid(g, root) {
		t.Fatal("refresh")
	}
	h.set("root", "") // locked
	g.Refresh(ctx)
	if valid(g, root) {
		t.Fatal("a locked account keeps its session")
	}
}

func TestSessionsExpireAndLogoutAllEndsThem(t *testing.T) {
	h := newHost()
	g := NewGate(h, SuperOnly)
	now := time.Now()
	g.now = func() time.Time { return now }
	a, _, _ := g.Login(ctx, "c", "alice", "alice secret")
	b, _, _ := g.Login(ctx, "c", "root", "root secret")
	g.Logout(a)
	if valid(g, a) || !valid(g, b) {
		t.Fatal("logout")
	}
	now = now.Add(SessionTTL + time.Second)
	if valid(g, b) {
		t.Fatal("expiry")
	}
	c, _, _ := g.Login(ctx, "c", "root", "root secret")
	g.LogoutAll()
	if valid(g, c) {
		t.Fatal("logout all")
	}
}

// A cookie seen by another service on the same host must not work from its address, and trying
// it must not sign the real user out.
func TestASessionBelongsToTheAddressThatSignedIn(t *testing.T) {
	g := NewGate(newHost(), SuperOnly)
	token, _, _ := g.Login(ctx, "10.0.0.2", "alice", "alice secret")
	if _, ok := g.Session(token, "10.0.0.3"); ok {
		t.Fatal("the session works from another address")
	}
	if err := g.Elevate(ctx, token, "10.0.0.3", "alice secret"); !errors.Is(err, ErrNoSession) {
		t.Fatal("another address elevates:", err)
	}
	if a, ok := g.Session(token, "10.0.0.2"); !ok || a.Name != "alice" {
		t.Fatal("the attempt ended the real session")
	}
	if _, ok := g.Session(token, "::ffff:10.0.0.2"); !ok {
		t.Fatal("the same IPv4 address, written as IPv6")
	}
	local, _, _ := g.Login(ctx, "127.0.0.1", "alice", "alice secret")
	if _, ok := g.Session(local, "::1"); !ok {
		t.Fatal("localhost is one address over IPv4 and IPv6")
	}
	if _, ok := g.Session(local, "10.0.0.2"); ok {
		t.Fatal("a local session works from the LAN")
	}
}

// Signing in as oneself must not make room for more guesses at somebody else's password.
func TestASuccessClearsOnlyTheSameAccountsFailures(t *testing.T) {
	h := newHost()
	g := NewGate(h, SuperOnly)
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }
	guessed := 0
	for range 20 {
		if _, _, err := g.Login(ctx, "10.0.0.9", "root", "guess"); errors.Is(err, ErrWrongPassword) {
			guessed++
		}
		g.Login(ctx, "10.0.0.9", "bob", "bob secret") // may not even use the panel
	}
	if guessed != maxFailures {
		t.Fatalf("%d guesses at root got through", guessed)
	}
	if _, _, err := g.Login(ctx, "10.0.0.8", "root", "root secret"); err != nil {
		t.Fatal("somebody else's guesses lock root out of its own address:", err)
	}
	// Four typos and then the right password: the count starts over.
	for range 3 {
		for range maxFailures - 1 {
			g.Login(ctx, "10.0.0.7", "alice", "typo")
		}
		if _, _, err := g.Login(ctx, "10.0.0.7", "alice", "alice secret"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOldFailuresExpire(t *testing.T) {
	g := NewGate(newHost(), SuperOnly)
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }
	for range 3 * maxFailures {
		if _, _, err := g.Login(ctx, "10.0.0.9", "alice", "typo"); !errors.Is(err, ErrWrongPassword) {
			t.Fatal("fewer than five typos a minute lock the address:", err)
		}
		now = now.Add(20 * time.Second)
	}
	now = now.Add(lockout)
	g.locked("anyone")
	if len(g.failed) != 0 {
		t.Fatal("expired failures stay in memory")
	}
}

func TestALockoutIsReportedOnce(t *testing.T) {
	g := NewGate(newHost(), SuperOnly)
	for range maxFailures {
		g.Login(ctx, "10.0.0.9", "alice", "guess")
	}
	if _, _, err := g.Login(ctx, "10.0.0.9", "alice", "guess"); !errors.Is(err, ErrLocked) || errors.Is(err, ErrStillLocked) {
		t.Fatal(err)
	}
	for range 3 {
		if _, _, err := g.Login(ctx, "10.0.0.9", "alice", "guess"); !errors.Is(err, ErrStillLocked) || !errors.Is(err, ErrLocked) {
			t.Fatal(err)
		}
	}
}
