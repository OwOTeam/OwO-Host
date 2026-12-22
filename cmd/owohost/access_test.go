package main

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"testing"
)

func panelCertificate(t *testing.T, dir string, hosts ...string) (*x509.Certificate, string) {
	t.Helper()
	certFile, keyFile, err := selfSigned(dir, hosts)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.LoadX509KeyPair(certFile, keyFile) // fails unless the key belongs to the certificate
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	return cert, keyFile
}

// Paired panels recognise this one by its key, so a certificate for another name must keep it.
func TestNewCertificateKeepsTheKey(t *testing.T) {
	dir := t.TempDir()
	first, keyFile := panelCertificate(t, dir, "localhost", "192.168.0.5")
	same, _ := panelCertificate(t, dir, "localhost", "192.168.0.5")
	if !same.Equal(first) {
		t.Fatal("a certificate that names every host is reused")
	}
	named, _ := panelCertificate(t, dir, "localhost", "192.168.0.5", "panel.example.com")
	if named.Equal(first) || named.VerifyHostname("panel.example.com") != nil {
		t.Fatal("the new name needs a new certificate")
	}
	if string(named.RawSubjectPublicKeyInfo) != string(first.RawSubjectPublicKeyInfo) {
		t.Fatal("the new certificate has another key")
	}
	if err := os.WriteFile(keyFile, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if replaced, _ := panelCertificate(t, dir, "other.example.com"); string(replaced.RawSubjectPublicKeyInfo) == string(first.RawSubjectPublicKeyInfo) {
		t.Fatal("a damaged key is replaced")
	}
}
