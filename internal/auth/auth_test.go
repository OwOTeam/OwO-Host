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

func TestOnlyAllowedAccountsSignIn(t *testing.T) {
	h := newHost()
	g := NewGate(h, SuperOnly)
	token, a, err := g.Login(ctx, "10.0.0.2", "alice", "alice secret")
	if err != nil || !a.Super || token == "" {
		t.Fatalf("%v %+v", err, a)
	}
	if got, ok := g.Session(token); !ok || got.Name != "alice" {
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
	if g.failed["10.0.0.6"].count != 0 {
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
	if !g.Valid(alice) {
		t.Fatal("a system that cannot answer ends sessions")
	}
	h.down = false
	h.set("alice", "alice secret", "alice") // taken out of sudo
	g.Refresh(ctx)
	if g.Valid(alice) || !g.Valid(root) {
		t.Fatal("refresh")
	}
	h.set("root", "") // locked
	g.Refresh(ctx)
	if g.Valid(root) {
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
	if g.Valid(a) || !g.Valid(b) {
		t.Fatal("logout")
	}
	now = now.Add(SessionTTL + time.Second)
	if g.Valid(b) {
		t.Fatal("expiry")
	}
	c, _, _ := g.Login(ctx, "c", "root", "root secret")
	g.LogoutAll()
	if g.Valid(c) {
		t.Fatal("logout all")
	}
}
