package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"time"

	"golang.org/x/term"

	"owohost/internal/auth"
)

const passwordFile = "password"

func defaultDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "owohost-data"
	}
	return filepath.Join(dir, "owohost")
}

// loadGate returns nil when no password has been set.
func loadGate(dir string) (*auth.Gate, error) {
	encoded, err := os.ReadFile(filepath.Join(dir, passwordFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return auth.NewGate(string(encoded))
}

func setPassword(args []string) error {
	flags := flag.NewFlagSet("passwd", flag.ExitOnError)
	dir := flags.String("data", defaultDataDir(), "directory for the password and certificate")
	flags.Parse(args)
	input := int(os.Stdin.Fd())
	if !term.IsTerminal(input) {
		return errors.New("run passwd in an interactive terminal")
	}
	read := func(prompt string) (string, error) {
		fmt.Print(prompt)
		value, err := term.ReadPassword(input)
		fmt.Println()
		return string(value), err
	}
	password, err := read("New password: ")
	if err != nil {
		return err
	}
	if len([]rune(password)) < auth.MinPassword {
		return fmt.Errorf("use at least %d characters", auth.MinPassword)
	}
	again, err := read("Repeat password: ")
	if err != nil {
		return err
	}
	if again != password {
		return errors.New("passwords differ")
	}
	encoded, err := auth.Hash(password)
	if err != nil {
		return err
	}
	if err := savePassword(*dir, encoded); err != nil {
		return err
	}
	fmt.Println("Password saved. Restart owohost to apply it.")
	return nil
}

// savePassword replaces the password file in one step, so a crash never leaves half a hash.
func savePassword(dir, encoded string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, passwordFile+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name()) // CreateTemp makes it 0600
	if _, err := temp.WriteString(encoded + "\n"); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), filepath.Join(dir, passwordFile))
}

// selfSigned creates a certificate once and reuses it afterwards.
func selfSigned(dir string, hosts []string) (certFile, keyFile string, err error) {
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	// Reused while it names every host; a new listen address needs a new certificate.
	if covers(certFile, keyFile, hosts) {
		return certFile, keyFile, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	template := x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "OwO! Host"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(0, 0, 825),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, host := range hosts {
		if ip := net.ParseIP(host); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
		} else {
			template.DNSNames = append(template.DNSNames, host)
		}
	}
	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return "", "", err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	// The key goes first: an existing certificate means both files are complete.
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}), 0o644); err != nil {
		return "", "", err
	}
	return certFile, keyFile, nil
}

// covers reports whether the certificate is there, with its key, and names every host.
func covers(certFile, keyFile string, hosts []string) bool {
	if _, err := os.Stat(keyFile); err != nil {
		return false
	}
	data, err := os.ReadFile(certFile)
	if err != nil {
		return false
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	return err == nil && !slices.ContainsFunc(hosts, func(h string) bool { return cert.VerifyHostname(h) != nil })
}
