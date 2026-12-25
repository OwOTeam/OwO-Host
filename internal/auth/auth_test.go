package auth

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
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

// newGate is a gate that refuses at once.
func newGate(v Verifier, allow func(Account) bool) *Gate {
	g := NewGate(v, allow)
	g.Refusal = 0
	return g
}

func valid(g *Gate, token string) bool {
	_, ok := g.Owner(token)
	return ok
}

func TestOnlyAllowedAccountsSignIn(t *testing.T) {
	h := newHost()
	g := newGate(h, SuperOnly)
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
	g := newGate(h, SuperOnly)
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
	g := newGate(h, SuperOnly)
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
	g := newGate(h, SuperOnly)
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

func TestRefreshEndsSessionsFromBeforeAPasswordChange(t *testing.T) {
	h := newHost()
	g := newGate(h, SuperOnly)
	mark := func(name, mark string) {
		h.mu.Lock()
		defer h.mu.Unlock()
		u := h.users[name]
		u.account.Mark = mark
		h.users[name] = u
	}
	mark("alice", "one")
	alice, _, _ := g.Login(ctx, "c", "alice", "alice secret")
	root, _, _ := g.Login(ctx, "c", "root", "root secret") // no mark, as from an older helper
	g.Refresh(ctx)
	mark("alice", "") // cannot say for a while
	g.Refresh(ctx)
	mark("alice", "one")
	mark("root", "first")
	g.Refresh(ctx)
	if !valid(g, alice) || !valid(g, root) {
		t.Fatal("nothing changed, but a session ended")
	}
	mark("alice", "") // and what was known before still counts
	g.Refresh(ctx)
	mark("alice", "two")
	g.Refresh(ctx)
	if valid(g, alice) || !valid(g, root) {
		t.Fatal("the session from before the new password goes on, or another one ended")
	}
	again, _, _ := g.Login(ctx, "c", "alice", "alice secret")
	g.Refresh(ctx)
	if a, ok := g.Owner(again); !ok || a.Mark != "two" {
		t.Fatalf("a session with the new password: %+v %v", a, ok)
	} else if out, _ := json.Marshal(a); strings.Contains(strings.ToLower(string(out)), "mark") || strings.Contains(string(out), "two") {
		t.Fatalf("the mark leaves the panel: %s", out)
	}
}

func TestSessionsExpireAndLogoutAllEndsThem(t *testing.T) {
	h := newHost()
	g := newGate(h, SuperOnly)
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
	g := newGate(newHost(), SuperOnly)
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
	g := newGate(h, SuperOnly)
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
	g := newGate(newHost(), SuperOnly)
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
	g := newGate(newHost(), SuperOnly)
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

// checks is a host whose password checks take a while, less for a name it does not know.
type checks struct{ *accounts }

func (h checks) Verify(ctx context.Context, name, password string) (Account, error) {
	if _, ok := h.users[name]; ok {
		time.Sleep(300 * time.Millisecond)
	}
	return h.accounts.Verify(ctx, name, password)
}

// How long a refusal takes must not say whether the account exists, and must not hold up others.
func TestRefusalsTakeTheSameTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHost()
		h.set("carol", "") // locked
		g := NewGate(checks{h}, SuperOnly)
		for i, try := range [][2]string{{"alice", "guess"}, {"nobody", "guess"}, {"carol", "guess"}, {"alice", ""}, {"", "guess"}, {"nobody", strings.Repeat("x", maxPassword+1)}} {
			start := time.Now()
			_, _, err := g.Login(ctx, "10.0.0."+strconv.Itoa(i+1), try[0], try[1])
			if took := time.Since(start); !errors.Is(err, ErrWrongPassword) || took != refusalTime {
				t.Errorf("%.20q: %v after %v", try, err, took)
			}
		}
		start := time.Now()
		for i := range 2 { // the second waits for the first
			go func() {
				g.Login(ctx, "10.0.1.1", "nobody", "guess")
				if took := time.Since(start); took != time.Duration(i+1)*refusalTime {
					t.Errorf("guess %d of one address after %v", i+1, took)
				}
			}()
			synctest.Wait()
		}
		if _, _, err := g.Login(ctx, "10.0.1.2", "alice", "alice secret"); err != nil || time.Since(start) != 300*time.Millisecond {
			t.Errorf("the right password from another address: %v after %v", err, time.Since(start))
		}
		gone, cancel := context.WithCancel(ctx)
		cancel()
		if _, _, err := g.Login(gone, "10.0.1.1", "alice", "alice secret"); !errors.Is(err, ErrUnavailable) {
			t.Error(err)
		}
		time.Sleep(3 * refusalTime)
	})
}
