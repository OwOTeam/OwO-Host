package sshkeys

import (
	"bytes"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
)

var (
	ErrNeedsPassphrase = errors.New("the key needs its passphrase")
	ErrPassphrase      = errors.New("wrong passphrase")
)

// HostKeyPrefix starts the ID of a key that stays in the user's ~/.ssh; the rest is the file name.
// The panel only reads those files: it keeps no copy and never changes them.
const HostKeyPrefix = "host:"

// Private key files are a few KiB; anything much larger is something else.
const maxKeyFile = 64 << 10

// HostKey describes one private key file. Type, fingerprint and public key are empty for an
// encrypted key in the old PEM format that has no .pub file beside it.
type HostKey struct {
	ID          string `json:"id"`
	Name        string `json:"name"` // the file name
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	PublicKey   string `json:"publicKey"`
	Encrypted   bool   `json:"encrypted"`
}

// ListHost returns the private keys in dir, by file name. A missing folder has none.
func ListHost(dir string) ([]HostKey, error) {
	files, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	keys := []HostKey{}
	for _, f := range files {
		data, err := readKeyFile(dir, f.Name())
		if errors.Is(err, ErrNoSuchKey) {
			continue
		}
		if err != nil {
			slog.Warn("read host key", "file", f.Name(), "error", err)
			continue
		}
		key := HostKey{ID: HostKeyPrefix + f.Name(), Name: f.Name()}
		var public ssh.PublicKey
		signer, err := ssh.ParsePrivateKey(data)
		var missing *ssh.PassphraseMissingError
		switch {
		case err == nil:
			public = signer.PublicKey()
		case errors.As(err, &missing):
			key.Encrypted = true
			public = missing.PublicKey
		default:
			continue // a format this panel cannot sign with
		}
		comment := ""
		if line, err := os.ReadFile(filepath.Join(dir, f.Name()+".pub")); err == nil {
			// A .pub left over from an older key would name the wrong one.
			if beside, c, _, _, err := ssh.ParseAuthorizedKey(line); err == nil && (public == nil || bytes.Equal(beside.Marshal(), public.Marshal())) {
				public, comment = beside, c
			}
		}
		if public != nil {
			key.Type, key.Fingerprint = public.Type(), ssh.FingerprintSHA256(public)
			key.PublicKey = strings.TrimSpace(strings.TrimSpace(string(ssh.MarshalAuthorizedKey(public))) + " " + comment)
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// readKeyFile returns the private key file with this name in dir, or ErrNoSuchKey when the name
// is not a plain file name or the file is not a private key.
func readKeyFile(dir, name string) ([]byte, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:`) {
		return nil, ErrNoSuchKey
	}
	path := filepath.Join(dir, name)
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoSuchKey
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxKeyFile {
		return nil, ErrNoSuchKey
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxKeyFile))
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(data, []byte("PRIVATE KEY-----")) {
		return nil, ErrNoSuchKey
	}
	return data, nil
}

// HostSigner unlocks a key in dir for signing in to another host. The passphrase is used only here.
func HostSigner(dir, name, passphrase string) (ssh.Signer, error) {
	data, err := readKeyFile(dir, name)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.ParsePrivateKey(data)
	var missing *ssh.PassphraseMissingError
	if !errors.As(err, &missing) {
		return signer, err
	}
	if passphrase == "" {
		return nil, ErrNeedsPassphrase
	}
	signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
	if errors.Is(err, x509.IncorrectPasswordError) {
		return nil, ErrPassphrase
	}
	return signer, err
}
