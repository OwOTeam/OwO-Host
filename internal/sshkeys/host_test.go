package sshkeys

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestHostKeysAreReadWhereTheyAre(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	open, _ := ssh.MarshalPrivateKey(private, "")
	locked, _ := ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte("open sesame"))
	signer, _ := ssh.NewSignerFromKey(private)
	public := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	write("deploy", pem.EncodeToMemory(open))
	write("deploy.pub", []byte(public+" me@laptop\n"))
	write("locked", pem.EncodeToMemory(locked))
	write("locked.pub", []byte(otherKey+"\n")) // left over from another key
	write("known_hosts", []byte("192.0.2.1 "+public+"\n"))
	write("config", []byte("Host x\n"))
	write("broken", []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nnot one\n"))
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}

	keys, err := ListHost(dir)
	if err != nil || len(keys) != 2 {
		t.Fatalf("only private keys are listed: %+v %v", keys, err)
	}
	fingerprint := ssh.FingerprintSHA256(signer.PublicKey())
	if k := keys[0]; k.ID != "host:deploy" || k.Encrypted || k.Fingerprint != fingerprint || k.PublicKey != public+" me@laptop" {
		t.Fatalf("%+v", k)
	}
	if k := keys[1]; !k.Encrypted || k.Fingerprint != fingerprint || k.PublicKey != public {
		t.Fatalf("a .pub of another key must not be used: %+v", k)
	}

	if _, err := HostSigner(dir, "deploy", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := HostSigner(dir, "locked", ""); !errors.Is(err, ErrNeedsPassphrase) {
		t.Fatal(err)
	}
	if _, err := HostSigner(dir, "locked", "guess"); !errors.Is(err, ErrPassphrase) {
		t.Fatal(err)
	}
	if _, err := HostSigner(dir, "locked", "open sesame"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "..", "../deploy", `..\deploy`, "sub/deploy", "C:deploy", "known_hosts", "folder", "gone"} {
		if _, err := HostSigner(dir, name, ""); !errors.Is(err, ErrNoSuchKey) {
			t.Fatalf("%q: %v", name, err)
		}
	}
	if keys, err := ListHost(filepath.Join(dir, "missing")); err != nil || len(keys) != 0 {
		t.Fatalf("%v %v", keys, err)
	}
}
