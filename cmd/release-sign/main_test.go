package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSignedFileVerifiesWithThePrintedKey(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "private.key")
	pubText, err := keygen(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keygen(keyFile); err == nil {
		t.Fatal("keygen must never overwrite an existing key")
	}
	sums := filepath.Join(dir, "SHA256SUMS.txt")
	os.WriteFile(sums, []byte(strings.Repeat("a", 64)+"  owo-host.zip\n"), 0o644)
	if err := sign(keyFile, sums); err != nil {
		t.Fatal(err)
	}
	pub, _ := base64.StdEncoding.DecodeString(pubText)
	sigText, _ := os.ReadFile(sums + ".sig")
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sigText)))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(sums)
	if !ed25519.Verify(pub, data, sig) {
		t.Fatal("the signature does not verify with the printed public key")
	}
	data[0] = 'b'
	if ed25519.Verify(pub, data, sig) {
		t.Fatal("an edited file must not verify")
	}
	if info, err := os.Stat(keyFile); err != nil || (os.PathSeparator == '/' && info.Mode().Perm() != 0o600) {
		t.Fatalf("private key permissions: %v %v", info, err)
	}
}

func TestSignRejectsAWrongKeyFile(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.key")
	os.WriteFile(bad, []byte("not a key"), 0o600)
	in := filepath.Join(dir, "x")
	os.WriteFile(in, []byte("x"), 0o644)
	if err := sign(bad, in); err == nil {
		t.Fatal("a bad key file must be refused")
	}
}
