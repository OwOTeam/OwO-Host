// Command release-sign makes the release signing key and signs SHA256SUMS.txt.
//
//	go run ./cmd/release-sign keygen -out private.key     prints the public key to compile in
//	go run ./cmd/release-sign sign -key private.key -in SHA256SUMS.txt
//
// Keep private.key off the repository and off any shared machine. Whoever holds it can make
// every installed panel accept their release.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"os"
)

func keygen(path string) (string, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	// O_EXCL: never overwrite a key that may already be in use.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	_, werr := fmt.Fprintln(f, base64.StdEncoding.EncodeToString(priv.Seed()))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return "", werr
	}
	return base64.StdEncoding.EncodeToString(pub), nil
}

func sign(keyPath, in string) error {
	raw, err := os.ReadFile(keyPath)
	if err != nil {
		return err
	}
	seed, err := base64.StdEncoding.DecodeString(string(trim(raw)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("the key file is not a release signing key")
	}
	data, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), data)
	return os.WriteFile(in+".sig", []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644)
}

func trim(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r' || b[len(b)-1] == ' ') {
		b = b[:len(b)-1]
	}
	return b
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: release-sign keygen -out FILE | sign -key FILE -in FILE")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	switch args[0] {
	case "keygen":
		out := flags.String("out", "", "where to write the private key")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if *out == "" {
			return errors.New("keygen needs -out")
		}
		pub, err := keygen(*out)
		if err != nil {
			return err
		}
		fmt.Println("Private key written to", *out, "- back it up and keep it secret.")
		fmt.Println("Add this line to trustedKeys in internal/update/verify.go:")
		fmt.Printf("\t%q,\n", pub)
		return nil
	case "sign":
		key := flags.String("key", "", "private key file")
		in := flags.String("in", "", "file to sign; the signature goes to <file>.sig")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if *key == "" || *in == "" {
			return errors.New("sign needs -key and -in")
		}
		return sign(*key, *in)
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "release-sign:", err)
		os.Exit(1)
	}
}
