package guide

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

var fresh = Profile{Tier: Standard}

// set saves a level and the guide's progress, as the panel's page does.
func set(s *Store, account, tier string, done bool) error {
	_, err := s.Change(account, Change{Tier: &tier, Done: &done})
	return err
}

func TestANewAccountHasTheGuideAheadUntilItIsDone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not-there-yet")
	s, err := Open(dir, nil)
	if err != nil || s.Get("alice") != fresh {
		t.Fatal(s.Get("alice"), err)
	}
	if err := set(s, "alice", Basic, true); err != nil {
		t.Fatal(err)
	}
	// The journal knows alice and bob by now, but the file exists: bob is new, not from before.
	again, err := Open(dir, []string{"alice", "bob"})
	if err != nil || again.Get("alice") != (Profile{Tier: Basic, Done: true}) || again.Get("bob") != fresh {
		t.Fatal(again.Get("alice"), again.Get("bob"), err)
	}
}

func TestAccountsFromBeforeTheGuideKeepEverything(t *testing.T) {
	dir := t.TempDir()
	if _, err := Open(dir, []string{"alice"}); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, nil)
	if err != nil || s.Get("alice") != (Profile{Tier: Full, Done: true}) || s.Get("carol") != fresh {
		t.Fatal(s.Get("alice"), s.Get("carol"), err)
	}
}

func TestAnUnknownTierIsRefused(t *testing.T) {
	s, _ := Open(t.TempDir(), nil)
	for _, tier := range []string{"", "root", "Full"} {
		if err := set(s, "alice", tier, true); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", tier, err)
		}
	}
	if s.Get("alice") != fresh {
		t.Fatal("a refused tier was kept")
	}
}

func TestADamagedFileIsSetAside(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "guide.json"), []byte("{not json"), 0o600)
	s, err := Open(dir, []string{"alice"})
	if err == nil || s.Get("alice").Tier != Full {
		t.Fatal(s.Get("alice"), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "guide.json.damaged")); err != nil {
		t.Fatal(err)
	}
	if err := set(s, "bob", Basic, false); err != nil {
		t.Fatal(err)
	}
	if again, err := Open(dir, nil); err != nil || again.Get("bob").Tier != Basic {
		t.Fatal(err)
	}
}

func TestIgnoringVMwareLastsUntilItIsInstalled(t *testing.T) {
	dir := t.TempDir()
	// A file from before the choice existed.
	os.WriteFile(filepath.Join(dir, "guide.json"), []byte(`{"schemaVersion":1,"accounts":{"alice":{"tier":"basic","done":true}}}`), 0o600)
	s, err := Open(dir, nil)
	if err != nil || s.Get("alice") != (Profile{Tier: Basic, Done: true}) {
		t.Fatal(s.Get("alice"), err)
	}
	yes := true
	want := Profile{Tier: Basic, Done: true, IgnoreVMware: true}
	if p, err := s.Change("alice", Change{IgnoreVMware: &yes}); err != nil || p != want {
		t.Fatal(p, err)
	}
	if err := set(s, "alice", Full, true); err != nil || !s.Get("alice").IgnoreVMware {
		t.Fatal("saving a level brought the reminder back", err)
	}
	again, _ := Open(dir, nil)
	if !again.Get("alice").IgnoreVMware {
		t.Fatal("not kept across restarts")
	}
	if err := again.VMwareFound(); err != nil {
		t.Fatal(err)
	}
	if last, _ := Open(dir, nil); last.Get("alice") != (Profile{Tier: Full, Done: true}) {
		t.Fatal(last.Get("alice"))
	}
}
