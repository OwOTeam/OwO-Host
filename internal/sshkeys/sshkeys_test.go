package sshkeys

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

var otherKey = func() string {
	public, _, _ := ed25519.GenerateKey(rand.Reader)
	key, _ := ssh.NewPublicKey(public)
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) + " laptop"
}()

func TestAuthorizedKeysKeepWhatTheyDoNotUnderstand(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".ssh", "authorized_keys")
	a, err := ReadAuthorized(path)
	if err != nil || a.Exists || len(a.Entries) != 0 {
		t.Fatalf("a missing file is an empty list: %+v %v", a, err)
	}
	if err := Add(path, a.Version, "not a key"); !errors.Is(err, ErrInvalidKey) {
		t.Fatal(err)
	}
	if err := Add(path, a.Version, otherKey+"\nssh-rsa injected"); !errors.Is(err, ErrInvalidKey) {
		t.Fatal("one line only", err)
	}
	original := "# managed by hand\n" + `from="10.0.0.0/8",no-pty ` + otherKey + "\nsomething sshd ignores\n"
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _ = ReadAuthorized(path)
	if len(a.Entries) != 1 || a.Entries[0].Comment != "laptop" || a.Entries[0].Options != `from="10.0.0.0/8",no-pty` {
		t.Fatalf("%+v", a.Entries)
	}
	if err := Add(path, a.Version, otherKey); !errors.Is(err, ErrDuplicate) {
		t.Fatal(err)
	}
	pair, _, err := OpenStore(t.TempDir()).Generate("panel", "ed25519", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := Add(path, "stale", pair.PublicKey); !errors.Is(err, ErrChanged) {
		t.Fatal("a change based on an old read must be refused", err)
	}
	if err := Add(path, a.Version, pair.PublicKey); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), original) {
		t.Fatalf("existing lines must stay as they were:\n%s", data)
	}
	if backup, _ := os.ReadFile(path + ".owohost.bak"); string(backup) != original {
		t.Fatal("the previous file is kept as a backup")
	}
	a, _ = ReadAuthorized(path)
	if err := Remove(path, a.Version, a.Entries[0].Fingerprint); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), "laptop") || !strings.Contains(string(data), "# managed by hand") || !strings.Contains(string(data), "something sshd ignores") {
		t.Fatalf("only that key goes:\n%s", data)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(path)
		dir, _ := os.Stat(filepath.Dir(path))
		if info.Mode().Perm() != 0o600 || dir.Mode().Perm() != 0o700 {
			t.Fatalf("sshd needs private files: %v %v", info.Mode(), dir.Mode())
		}
	}
}

func TestGeneratedPairsSignAndExport(t *testing.T) {
	store := OpenStore(t.TempDir())
	if _, _, err := store.Generate("bad\nname", "ed25519", false, ""); !errors.Is(err, ErrInvalidName) {
		t.Fatal(err)
	}
	if _, _, err := store.Generate("x", "dsa", false, ""); !errors.Is(err, ErrKind) {
		t.Fatal(err)
	}
	pair, export, err := store.Generate("panel key", "ed25519", true, "open sesame")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ssh.ParsePrivateKey(export); err == nil {
		t.Fatal("a download with a passphrase must be encrypted")
	}
	if _, err := ssh.ParsePrivateKeyWithPassphrase(export, []byte("open sesame")); err != nil {
		t.Fatal(err)
	}
	signer, err := store.Signer(pair.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ssh.FingerprintSHA256(signer.PublicKey()) != pair.Fingerprint || !strings.HasSuffix(pair.PublicKey, " panel key") {
		t.Fatalf("%+v", pair)
	}
	list, _ := store.List()
	if len(list) != 1 || list[0].ID != pair.ID {
		t.Fatalf("%+v", list)
	}
	if _, err := store.Signer("../../etc/passwd"); !errors.Is(err, ErrNoSuchKey) {
		t.Fatal("ids are checked before they become paths", err)
	}
	if err := store.Delete(pair.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Signer(pair.ID); !errors.Is(err, ErrNoSuchKey) {
		t.Fatal(err)
	}
}

// Two browsers that read the same version: one change wins, the other is told to read again.
func TestConcurrentEditsDoNotOverwriteEachOther(t *testing.T) {
	path := filepath.Join(t.TempDir(), "authorized_keys")
	store := OpenStore(t.TempDir())
	for range 30 {
		os.Remove(path)
		a, _ := ReadAuthorized(path)
		results := make(chan error, 2)
		for range 2 {
			pair, _, err := store.Generate("panel", "ed25519", false, "")
			if err != nil {
				t.Fatal(err)
			}
			go func() { results <- Add(path, a.Version, pair.PublicKey) }()
		}
		first, second := <-results, <-results
		if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), ErrChanged) {
			t.Fatalf("%v, %v", first, second)
		}
		if now, _ := ReadAuthorized(path); len(now.Entries) != 1 {
			t.Fatalf("%+v", now.Entries)
		}
	}
}
