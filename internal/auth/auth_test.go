package auth

import (
	"errors"
	"testing"
	"time"
)

func TestLoginLockoutAndExpiry(t *testing.T) {
	encoded, err := Hash("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewGate(encoded)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	g.now = func() time.Time { return now }

	for range maxFailures {
		if _, err := g.Login("a", "wrong"); !errors.Is(err, ErrWrongPassword) {
			t.Fatal(err)
		}
	}
	if _, err := g.Login("a", "correct horse battery"); !errors.Is(err, ErrLocked) {
		t.Fatal("locked client got in", err)
	}
	if _, err := g.Login("b", "correct horse battery"); err != nil {
		t.Fatal("other clients are not locked", err)
	}
	now = now.Add(lockout + time.Second)
	token, err := g.Login("a", "correct horse battery")
	if err != nil || !g.Valid(token) {
		t.Fatal(err)
	}
	now = now.Add(SessionTTL)
	if g.Valid(token) {
		t.Fatal("expired session accepted")
	}
	token, _ = g.Login("a", "correct horse battery")
	g.Logout(token)
	if g.Valid(token) || g.Valid("") {
		t.Fatal("logged out session accepted")
	}
}

func TestRejectsDamagedPasswordFile(t *testing.T) {
	for _, encoded := range []string{"", "plain", "pbkdf2-sha256$x$AA$AA", "pbkdf2-sha256$1$AA$AA"} {
		if _, err := NewGate(encoded); err == nil {
			t.Fatalf("accepted %q", encoded)
		}
	}
}
