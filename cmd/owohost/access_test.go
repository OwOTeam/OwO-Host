package main

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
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

// writeCertificate stores a certificate as an earlier version made it, for hosts and valid until end.
func writeCertificate(t *testing.T, dir string, end time.Time, hosts ...string) *x509.Certificate {
	t.Helper()
	key, err := panelKey(filepath.Join(dir, "key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	template := x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "OwO! Host"}, NotBefore: time.Now().AddDate(0, 0, -800), NotAfter: end}
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
		} else {
			template.DNSNames = append(template.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cert.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	return cert
}

func TestACertificateIsRenewedBeforeItExpires(t *testing.T) {
	dir := t.TempDir()
	good := writeCertificate(t, dir, time.Now().AddDate(0, 0, 60), "localhost")
	if kept, _ := panelCertificate(t, dir, "localhost"); !kept.Equal(good) {
		t.Fatal("a valid certificate of an earlier version stays")
	}
	for _, end := range []time.Time{time.Now().AddDate(0, 0, 10), time.Now().AddDate(0, 0, -1)} {
		old := writeCertificate(t, dir, end, "localhost")
		renewed, _ := panelCertificate(t, dir, "localhost")
		if time.Until(renewed.NotAfter) < 800*24*time.Hour || string(renewed.RawSubjectPublicKeyInfo) != string(old.RawSubjectPublicKeyInfo) {
			t.Fatalf("valid until %v", renewed.NotAfter)
		}
		if renewed.Subject.String() != "CN=localhost" {
			t.Fatal("the name tells what runs here:", renewed.Subject)
		}
	}
}
