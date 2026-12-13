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

func TestChangePassword(t *testing.T) {
	encoded, _ := Hash("correct horse battery")
	g, _ := NewGate(encoded)
	mine, _ := g.Login("a", "correct horse battery")
	other, _ := g.Login("b", "correct horse battery")
	saved := ""
	save := func(e string) error { saved = e; return nil }

	if err := g.ChangePassword("nobody", "a", "correct horse battery", "a brand new secret", save); !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}
	if err := g.ChangePassword(mine, "a", "wrong", "a brand new secret", save); !errors.Is(err, ErrWrongPassword) {
		t.Fatal(err)
	}
	if err := g.ChangePassword(mine, "a", "correct horse battery", "short", save); !errors.Is(err, ErrShortPassword) {
		t.Fatal(err)
	}
	if err := g.ChangePassword(mine, "a", "correct horse battery", "correct horse battery", save); !errors.Is(err, ErrSamePassword) {
		t.Fatal(err)
	}
	failing := func(string) error { return errors.New("disk full") }
	if err := g.ChangePassword(mine, "a", "correct horse battery", "a brand new secret", failing); err == nil {
		t.Fatal("a failed save must be reported")
	}
	if _, err := g.Login("c", "correct horse battery"); err != nil {
		t.Fatal("a failed save must keep the old password", err)
	}
	if saved != "" {
		t.Fatal("nothing was saved yet")
	}
	if err := g.ChangePassword(mine, "a", "correct horse battery", "a brand new secret", save); err != nil {
		t.Fatal(err)
	}
	if _, err := NewGate(saved); err != nil {
		t.Fatal("the saved hash must load", err)
	}
	if !g.Valid(mine) || g.Valid(other) {
		t.Fatal("changing the password keeps this session and ends the others")
	}
	if _, err := g.Login("d", "correct horse battery"); !errors.Is(err, ErrWrongPassword) {
		t.Fatal("the old password still works", err)
	}
	if _, err := g.Login("d", "a brand new secret"); err != nil {
		t.Fatal(err)
	}
}

func TestWrongCurrentPasswordCountsTowardsLockout(t *testing.T) {
	encoded, _ := Hash("correct horse battery")
	g, _ := NewGate(encoded)
	token, _ := g.Login("a", "correct horse battery")
	for range maxFailures {
		g.ChangePassword(token, "a", "guess", "a brand new secret", func(string) error { return nil })
	}
	if err := g.Elevate(token, "a", "correct horse battery"); !errors.Is(err, ErrLocked) {
		t.Fatal("guessing through the settings page must be limited like logins", err)
	}
}

func TestElevationExpires(t *testing.T) {
	encoded, _ := Hash("correct horse battery")
	g, _ := NewGate(encoded)
	now := time.Now()
	g.now = func() time.Time { return now }
	token, _ := g.Login("a", "correct horse battery")
	if g.Elevated(token) {
		t.Fatal("signing in is not enough for sensitive actions")
	}
	if err := g.Elevate("nobody", "a", "correct horse battery"); !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}
	if err := g.Elevate(token, "a", "wrong"); !errors.Is(err, ErrWrongPassword) || g.Elevated(token) {
		t.Fatal(err)
	}
	if err := g.Elevate(token, "a", "correct horse battery"); err != nil || !g.Elevated(token) {
		t.Fatal(err)
	}
	now = now.Add(ElevatedTTL + time.Second)
	if g.Elevated(token) || !g.Valid(token) {
		t.Fatal("elevation ends after ElevatedTTL; the session does not")
	}
}
