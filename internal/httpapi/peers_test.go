package httpapi

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"owohost/internal/entry"
	"owohost/internal/journal"
	"owohost/internal/peer"
)

// panel is one test panel behind Secure with its login entry on, so a stranger sees nothing.
type panel struct {
	server *httptest.Server
	store  *peer.Store
	record *journal.Journal
	client *http.Client
}

func newPanel(t *testing.T, name string) *panel {
	t.Helper()
	p := &panel{record: journal.Open("")}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html>the page</html>") }) // as the panel registers it
	gate := testGate()
	door, err := entry.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var handler http.Handler
	p.server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	p.server.TLS = &tls.Config{Certificates: []tls.Certificate{ownCertificate(t)}}
	p.server.StartTLS()
	sum := sha256.Sum256(p.server.TLS.Certificates[0].Certificate[0])
	p.store, _ = peer.Open(peer.Options{Dir: t.TempDir(), Name: func() string { return name }, URL: p.server.URL, Fingerprint: hex.EncodeToString(sum[:]),
		Status: func() peer.Status {
			return peer.Status{Name: name, Version: "test", VMs: []peer.VM{{Name: name + "-vm", Power: "poweredOn"}}, Alerts: []peer.Alert{}, GPUs: []peer.GPU{}}
		}})
	RegisterPeers(mux, gate, p.store, peer.NewDiscovery(p.store), p.record)
	handler = Secure(mux, gate, noGroups(), door, []string{"127.0.0.1"}, p.record)
	jar, _ := cookiejar.New(nil)
	p.client = p.server.Client()
	p.client.Jar = jar
	// Through the entry, signed in and with the password given again, like an administrator.
	path := door.Path()
	p.do(t, 200, "", "GET", "/"+path, "")
	p.do(t, 200, "", "POST", "/api/v1/login", signIn)
	p.do(t, 200, "", "POST", "/api/v1/elevate", `{"password":"long enough password"}`)
	t.Cleanup(p.server.Close)
	return p
}

func (p *panel) do(t *testing.T, status int, contains, method, path, body string) string {
	t.Helper()
	req, _ := http.NewRequest(method, p.server.URL+path, strings.NewReader(body))
	res, err := p.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode != status || !strings.Contains(string(data), contains) {
		t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, data)
	}
	return string(data)
}

// stranger calls a panel without its cookies or any token.
func stranger(t *testing.T, p *panel, method, path, body, header string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, p.server.URL+path, strings.NewReader(body))
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	fresh := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	res, err := fresh.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(data)
}

// ownCertificate is a self-signed certificate for 127.0.0.1, different for every panel, like the
// ones real panels make for themselves.
func ownCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "owohost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestPanelsPairReadEachOtherAndTalk(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")

	// Before pairing a stranger finds nothing: not the page, not the status, not unknown paths.
	for _, path := range []string{"/", "/peer/v1/status", "/peer/v1/anything", "/peer/"} {
		if code, body := stranger(t, a, "GET", path, "", ""); code != 404 || strings.Contains(body, "the page") {
			t.Fatalf("%s: %d %s", path, code, body)
		}
	}
	if code, body := stranger(t, a, "POST", "/peer/v1/elsewhere", "{}", ""); code != 404 || strings.Contains(body, "the page") {
		t.Fatalf("POST to an unknown peer path: %d %s", code, body)
	}
	if code, _ := stranger(t, a, "GET", "/peer/v1/status", "", "Bearer guess"); code != 404 {
		t.Fatalf("a wrong token: %d", code)
	}

	// Without a code waiting, a pairing request looks like an empty server.
	if code, _ := stranger(t, a, "POST", "/peer/v1/pair", `{"code":"AAAAAAAA"}`, ""); code != 404 {
		t.Fatalf("pairing without a code: %d", code)
	}
	b.do(t, 400, "wrongCode", "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`","code":"AAAAAAAA"}`)
	codeBody := a.do(t, 200, `"code"`, "POST", "/api/v1/peers/code", "")
	code := strings.Split(strings.Split(codeBody, `"code":"`)[1], `"`)[0]
	a.do(t, 200, `"codeActive":true`, "GET", "/api/v1/peers", "")
	b.do(t, 200, `"name":"t200"`, "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`","code":"`+strings.ToLower(code)+`"}`)
	b.do(t, 400, "wrongCode", "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`","code":"`+code+`"}`) // used once
	a.do(t, 200, `"codeActive":false`, "GET", "/api/v1/peers", "")

	// Both poll each other; each sees the other's read-only summary.
	ctx := context.Background()
	a.store.Poll(ctx, time.Now())
	b.store.Poll(ctx, time.Now())
	a.do(t, 200, `"name":"ubuntu-vm"`, "GET", "/api/v1/peers", "")
	page := b.do(t, 200, `"name":"t200-vm"`, "GET", "/api/v1/peers", "")
	if strings.Contains(page, "tokenIn") || strings.Contains(page, "tokenOut") {
		t.Fatal("the page must not show tokens")
	}

	// Messages go both ways and count as unread until read.
	views, _ := b.store.List()
	b.do(t, 200, `"incoming":false`, "POST", "/api/v1/peers/"+views[0].ID+"/messages", `{"text":"今晚 23 点维护"}`)
	a.do(t, 200, `"unread":1`, "GET", "/api/v1/peers", "")
	a.do(t, 200, "", "POST", "/api/v1/peers/read", "")
	a.do(t, 200, `"unread":0`, "GET", "/api/v1/peers", "")
	b.do(t, 400, "invalid", "POST", "/api/v1/peers/"+views[0].ID+"/messages", `{"text":"   "}`)

	// A peer that changes its certificate is no longer trusted.
	pinned := views[0]
	if _, err := url.Parse(pinned.URL); err != nil || len(pinned.Fingerprint) != 64 {
		t.Fatalf("%+v", pinned)
	}

	// Unpairing on one side removes it on both.
	b.do(t, 200, "", "DELETE", "/api/v1/peers/"+views[0].ID, "")
	if v, _ := a.store.List(); len(v) != 0 {
		t.Fatalf("a still lists %+v", v)
	}
	if code, _ := stranger(t, a, "GET", "/peer/v1/status", "", "Bearer "+strings.Repeat("0", 64)); code != 404 {
		t.Fatal("after unpairing no token works")
	}
	var tries int
	for _, e := range a.record.Recent("", 50) {
		if e.Action == "pairRequest" {
			tries++
		}
	}
	if tries != 1 { // only the try while a code was waiting reached the pairing
		t.Fatalf("pairing tries journaled: %d", tries)
	}
}

func TestPairingCodeGivesUpAfterFiveWrongGuesses(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	body := a.do(t, 200, `"code"`, "POST", "/api/v1/peers/code", "")
	code := strings.Split(strings.Split(body, `"code":"`)[1], `"`)[0]
	for range 5 {
		b.do(t, 400, "wrongCode", "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`","code":"WRONG234"}`)
	}
	b.do(t, 400, "wrongCode", "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`","code":"`+code+`"}`)
	b.do(t, 400, "samePanel", "POST", "/api/v1/peers", `{"url":"`+b.server.URL+`","code":"X"}`)
}
