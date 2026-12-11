package secret

import (
	"bytes"
	"errors"
	"runtime"
	"testing"
)

func TestProtectRoundTrip(t *testing.T) {
	blob, kind, err := Protect([]byte("hunter2-secret"))
	if err != nil {
		t.Fatal(err)
	}
	want := "plain"
	if runtime.GOOS == "windows" {
		want = "dpapi"
		if bytes.Contains(blob, []byte("hunter2")) {
			t.Fatal("on Windows the secret must be encrypted, not stored as it is")
		}
	}
	if kind != want {
		t.Fatalf("kind %q, want %q", kind, want)
	}
	got, err := Unprotect(blob, kind)
	if err != nil || string(got) != "hunter2-secret" {
		t.Fatalf("%q %v", got, err)
	}
	// Whatever is returned must be a copy: changing it must not change what was stored.
	got[0] = 'X'
	if again, _ := Unprotect(blob, kind); string(again) != "hunter2-secret" {
		t.Fatalf("shared memory: %q", again)
	}
}

func TestUnprotectRefusesWhatItCannotRead(t *testing.T) {
	if _, err := Unprotect([]byte("x"), "from-another-system"); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("%v", err)
	}
	if runtime.GOOS == "windows" {
		if _, err := Unprotect([]byte("not dpapi data"), "dpapi"); !errors.Is(err, ErrUnreadable) {
			t.Fatalf("damaged data: %v", err)
		}
	} else if _, err := Unprotect([]byte("x"), "dpapi"); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("data protected on Windows cannot be read here: %v", err)
	}
}
