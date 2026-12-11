package update

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"strings"
)

// trustedKeys holds the release signing public keys, base64 encoded. It is empty until the
// maintainer generates a key with `go run ./cmd/release-sign keygen` and lists it here; a list
// allows a new key to be added before an old one is retired. With no key the panel only
// reports new versions and never installs them.
var trustedKeys = []string{
	"v44zVxjiQTXX7YVwejTW82nLmeUZ9SyNx00pvnoazns=",
}

func decodeKeys(encoded []string) []ed25519.PublicKey {
	var keys []ed25519.PublicKey
	for _, k := range encoded {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(k))
		if err == nil && len(raw) == ed25519.PublicKeySize {
			keys = append(keys, ed25519.PublicKey(raw))
		}
	}
	return keys
}

// verifySignature accepts the file when any trusted key signed it. The signature file holds
// the 64 signature bytes in base64.
func verifySignature(keys []ed25519.PublicKey, signed, signature []byte) error {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signature)))
	if err != nil || len(raw) != ed25519.SignatureSize {
		return ErrBadSignature
	}
	for _, key := range keys {
		if ed25519.Verify(key, signed, raw) {
			return nil
		}
	}
	return ErrBadSignature
}

// checksumFor finds the SHA-256 of one file in a `sha256sum` style list.
func checksumFor(sums []byte, name string) (string, error) {
	found := ""
	scan := bufio.NewScanner(bytes.NewReader(sums))
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != name {
			continue
		}
		if found != "" || len(fields[0]) != 64 {
			return "", ErrBadChecksums
		}
		found = strings.ToLower(fields[0])
	}
	if found == "" {
		return "", ErrBadChecksums
	}
	return found, nil
}
