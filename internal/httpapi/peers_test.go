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
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"owohost/internal/entry"
	"owohost/internal/journal"
	"owohost/internal/overview"
	"owohost/internal/peer"
)

// panel is one test panel behind Secure with its login entry on, so a stranger sees nothing.
type panel struct {
	server *httptest.Server
	store  *peer.Store
	record *journal.Journal
	client *http.Client
	shown  atomic.Pointer[tls.Certificate]
	open   atomic.Int32 // connections to it
	sync   *overview.Sync
	gone   atomic.Bool // the host has no alice
	old    atomic.Bool // a version from before the overview sync
}

// show changes the certificate the panel answers with, as a restart with a new one does.
func (p *panel) show(c tls.Certificate) { p.shown.Store(&c) }

func (p *panel) fingerprint() string {
	sum := sha256.Sum256(p.shown.Load().Certificate[0])
	return hex.EncodeToString(sum[:])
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
	p.server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.old.Load() && r.URL.Path == "/peer/v1/overview" {
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	p.show(ownCertificate(t, newKey(t)))
	p.server.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return &tls.Config{Certificates: []tls.Certificate{*p.shown.Load()}}, nil
	}}
	p.server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			p.open.Add(1)
		case http.StateClosed:
			p.open.Add(-1)
		}
	}
	p.server.StartTLS()
	p.store, _ = peer.Open(peer.Options{Dir: t.TempDir(), Name: func() string { return name }, Self: func() (string, string) { return p.server.URL, p.fingerprint() },
		Status: func() peer.Status {
			return peer.Status{Name: name, Version: "test", VMs: []peer.VM{{Name: name + "-vm", Power: "poweredOn"}}, Alerts: []peer.Alert{}, GPUs: []peer.GPU{}}
		}})
	RegisterPeers(mux, gate, p.store, peer.NewDiscovery(p.store), p.record)
	layouts, _ := overview.Open(t.TempDir())
	p.sync = NewOverviewSync(layouts, p.store, someAccounts{p})
	RegisterOverview(mux, p.sync, p.store, p.record)
	handler = Secure(mux, gate, noGroups(), door, []string{"127.0.0.1"}, p.record)
	jar, _ := cookiejar.New(nil)
	p.client = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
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

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// ownCertificate is a self-signed certificate for 127.0.0.1, different for every panel, like the
// ones real panels make for themselves.
func ownCertificate(t *testing.T, key *ecdsa.PrivateKey) tls.Certificate {
	t.Helper()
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
	b.do(t, 400, "wrongCode", "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`","fingerprint":"`+a.fingerprint()+`","code":"AAAAAAAA"}`)
	codeBody := a.do(t, 200, `"code"`, "POST", "/api/v1/peers/code", "")
	code := strings.Split(strings.Split(codeBody, `"code":"`)[1], `"`)[0]
	a.do(t, 200, `"codeActive":true`, "GET", "/api/v1/peers", "")
	b.do(t, 200, `"name":"t200"`, "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`","fingerprint":"`+a.fingerprint()+`","code":"`+strings.ToLower(code)+`"}`)
	b.do(t, 400, "wrongCode", "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`","fingerprint":"`+a.fingerprint()+`","code":"`+code+`"}`) // used once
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
		b.do(t, 400, "wrongCode", "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`","fingerprint":"`+a.fingerprint()+`","code":"WRONG234"}`)
	}
	b.do(t, 400, "wrongCode", "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`","fingerprint":"`+a.fingerprint()+`","code":"`+code+`"}`)
	b.do(t, 400, "samePanel", "POST", "/api/v1/peers", `{"url":"`+b.server.URL+`","fingerprint":"`+b.fingerprint()+`","code":"X"}`)
}

// The code goes only to the certificate the administrator compared, whatever the page sends.
func TestTheCodeGoesOnlyToTheComparedCertificate(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	var asked atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		json.NewEncoder(w).Encode(peer.PairReply{Name: "t200", Token: strings.Repeat("x", 64)})
	}))
	defer other.Close()
	sum := sha256.Sum256(other.Certificate().Raw)
	shown := hex.EncodeToString(sum[:])

	// The first step shows what answers there and sends nothing.
	b.do(t, 200, `"fingerprint":"`+shown+`"`, "POST", "/api/v1/peers/check", `{"url":"`+other.URL+`"}`)
	b.do(t, 200, `"url":"`+a.server.URL+`"`, "POST", "/api/v1/peers/check", `{"url":"`+a.server.URL+`/k3f9x2ab"}`)
	b.do(t, 200, a.fingerprint(), "POST", "/api/v1/peers/check", `{"url":"`+a.server.URL+`","fingerprint":"`+a.fingerprint()+`"}`)
	b.do(t, 400, "samePanel", "POST", "/api/v1/peers/check", `{"url":"`+b.server.URL+`"}`)
	b.do(t, 400, "invalid", "POST", "/api/v1/peers/check", `{"url":"http://127.0.0.1:1"}`)
	b.do(t, 502, "unreachable", "POST", "/api/v1/peers/check", `{"url":"https://127.0.0.1:1"}`)

	// One found on the network has to show the certificate it announced.
	b.do(t, 409, "certMismatch", "POST", "/api/v1/peers/check", `{"url":"`+other.URL+`","fingerprint":"`+a.fingerprint()+`"}`)
	if e := b.record.Recent("", 1)[0]; e.Action != "pair" || e.Result != "certMismatch" || e.Detail != other.URL {
		t.Fatalf("%+v", e)
	}

	b.do(t, 409, "certChanged", "POST", "/api/v1/peers", `{"url":"`+other.URL+`","fingerprint":"`+a.fingerprint()+`","code":"AAAAAAAA"}`)
	for _, missing := range []string{"", `"fingerprint":"",`, `"fingerprint":"abcd",`} {
		b.do(t, 400, "invalid", "POST", "/api/v1/peers", `{"url":"`+other.URL+`",`+missing+`"code":"AAAAAAAA"}`)
	}
	if n := asked.Load(); n != 0 {
		t.Fatalf("%d requests reached a panel nobody compared", n)
	}

	// Another certificate since the comparison: compared again, it pairs.
	body := a.do(t, 200, `"code"`, "POST", "/api/v1/peers/code", "")
	code := strings.Split(strings.Split(body, `"code":"`)[1], `"`)[0]
	compared := a.fingerprint()
	a.show(ownCertificate(t, newKey(t)))
	pair := func(fingerprint string) string {
		return `{"url":"` + a.server.URL + `","fingerprint":"` + fingerprint + `","code":"` + code + `"}`
	}
	b.do(t, 409, "certChanged", "POST", "/api/v1/peers", pair(compared))
	b.do(t, 200, "t200", "POST", "/api/v1/peers", pair(a.fingerprint()))
	if v := onlyPeer(t, b); v.Fingerprint != a.fingerprint() {
		t.Fatalf("%+v", v)
	}
}

// Reading a certificate makes the host connect somewhere, so it asks for the password like pairing.
func TestComparingNeedsThePasswordAgain(t *testing.T) {
	p := newPanel(t, "t200")
	p.do(t, 200, "", "POST", "/api/v1/logout", "")
	p.do(t, 401, "loginRequired", "POST", "/api/v1/peers/check", `{"url":"https://127.0.0.1:1"}`)
	p.do(t, 200, "", "POST", "/api/v1/login", signIn)
	p.do(t, 403, "elevationRequired", "POST", "/api/v1/peers/check", `{"url":"https://127.0.0.1:1"}`)
}

// Panels up to v0.20.0 send and expect exactly this, in both roles.
func TestPairingWithAnEarlierVersion(t *testing.T) {
	p := newPanel(t, "new")
	body := p.do(t, 200, `"code"`, "POST", "/api/v1/peers/code", "")
	code := strings.Split(strings.Split(body, `"code":"`)[1], `"`)[0]
	status, answer := stranger(t, p, "POST", "/peer/v1/pair", `{"code":"`+code+`","name":"old","url":"https://192.168.0.5:8780","fingerprint":"`+strings.Repeat("a", 64)+`","token":"`+strings.Repeat("b", 64)+`"}`, "")
	var reply map[string]string
	if json.Unmarshal([]byte(answer), &reply); status != 200 || reply["name"] != "new" || len(reply["token"]) != 64 || len(reply) != 2 {
		t.Fatalf("%d %s", status, answer)
	}

	var got map[string]string
	old := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/peer/v1/pair" {
			http.NotFound(w, r)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		io.WriteString(w, `{"name":"old","token":"`+strings.Repeat("c", 64)+`"}`)
	}))
	defer old.Close()
	sum := sha256.Sum256(old.Certificate().Raw)
	p.do(t, 200, `"name":"old"`, "POST", "/api/v1/peers", `{"url":"`+old.URL+`","fingerprint":"`+hex.EncodeToString(sum[:])+`","code":"K7Q2M9XB"}`)
	if len(got) != 5 || got["code"] != "K7Q2M9XB" || got["name"] != "new" || got["url"] != p.server.URL || got["fingerprint"] != p.fingerprint() || len(got["token"]) != 64 {
		t.Fatalf("%v", got)
	}
}

// refusedPairings sends pairing requests that carry no code, and says how many the panel answered
// as pairing requests and how many entries they left.
func refusedPairings(t *testing.T, p *panel, body string, header http.Header) (answered, entries int) {
	t.Helper()
	outside := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	for range 50 {
		req, _ := http.NewRequest("POST", p.server.URL+"/peer/v1/pair", strings.NewReader(body))
		req.Header = header.Clone()
		res, err := outside.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			answered++
		}
	}
	for _, e := range p.record.Recent("", 500) {
		if e.Action == "pairRequest" {
			entries++
		}
	}
	return answered, entries
}

// Whatever a request without the code looks like, five of them end the pairing, and with it what they
// can write into the operation history.
func TestIncompletePairingRequestsUseUpTheCodeToo(t *testing.T) {
	for _, body := range []string{"{}", "not json", `{"code":"AAAAAAAA","name":"x"}`} {
		p := newPanel(t, "t200")
		p.do(t, 200, `"code"`, "POST", "/api/v1/peers/code", "")
		if answered, entries := refusedPairings(t, p, body, http.Header{}); answered != 5 || entries != 5 {
			t.Errorf("%s: %d answered, %d entries", body, answered, entries)
		}
		p.do(t, 200, `"codeActive":false`, "GET", "/api/v1/peers", "")
	}
}

// A web page open in someone's browser cannot use up the tries.
func TestAWebPageCannotEndThePairing(t *testing.T) {
	p := newPanel(t, "t200")
	p.do(t, 200, `"code"`, "POST", "/api/v1/peers/code", "")
	for _, header := range []http.Header{{"Origin": {"https://elsewhere.example"}}, {"Sec-Fetch-Site": {"cross-site"}}} {
		if answered, entries := refusedPairings(t, p, "{}", header); answered != 0 || entries != 0 {
			t.Errorf("%v: %d answered, %d entries", header, answered, entries)
		}
	}
	p.do(t, 200, `"codeActive":true`, "GET", "/api/v1/peers", "")
}

// A paired panel has room for what people do, not for filling the history.
func TestAPairedPanelIsSlowedDown(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	pairPanels(t, a, b)
	b.record.Add(journal.Entry{Client: "10.0.0.9", User: "mallory", Kind: "login", Result: "wrongPassword"})
	id := onlyPeer(t, a).ID
	ask := func(times int, path string, body map[string]any) (passed int) {
		for range times {
			switch err := a.store.Ask(context.Background(), id, path, body, nil); {
			case err == nil:
				passed++
			case !errors.Is(err, peer.ErrTooFast):
				t.Fatal(err)
			}
		}
		return passed
	}
	if n := ask(60, "/peer/v1/messages", map[string]any{"from": "alice", "text": "hi"}); n < 30 || n > 35 {
		t.Errorf("%d of 60 messages passed", n)
	}
	a.do(t, 429, "tooFast", "POST", "/api/v1/peers/"+id+"/messages", `{"text":"one more"}`)
	if n := ask(60, "/peer/v1/overview", map[string]any{"op": "copy", "account": "alice"}); n < 30 || n > 35 {
		t.Errorf("%d of 60 copies passed", n)
	}
	if n := ask(100, "/peer/v1/overview", map[string]any{"op": "read", "account": "alice"}); n == 0 || n == 100 {
		t.Errorf("%d of 100 reads passed", n)
	}
	kept := false
	for _, e := range b.record.Recent("", 500) {
		kept = kept || e.User == "mallory"
	}
	if !kept {
		t.Error("the history lost an earlier entry")
	}
}

// pairPanels pairs b with a and reads both statuses once.
func pairPanels(t *testing.T, a, b *panel) {
	t.Helper()
	body := a.do(t, 200, `"code"`, "POST", "/api/v1/peers/code", "")
	code := strings.Split(strings.Split(body, `"code":"`)[1], `"`)[0]
	b.do(t, 200, "", "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`","fingerprint":"`+a.fingerprint()+`","code":"`+code+`"}`)
	a.store.Poll(context.Background(), time.Now())
	b.store.Poll(context.Background(), time.Now())
}

func onlyPeer(t *testing.T, p *panel) peer.View {
	t.Helper()
	views, _ := p.store.List()
	if len(views) != 1 {
		t.Fatalf("want one peer: %+v", views)
	}
	return views[0]
}

// A certificate for another address or name keeps the key, and the pairing, on both sides.
func TestPeerWithARenewedCertificateStaysPaired(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	pairPanels(t, a, b)
	for _, p := range []*panel{a, b} {
		p.show(ownCertificate(t, p.shown.Load().PrivateKey.(*ecdsa.PrivateKey)))
	}
	for _, side := range []struct{ here, there *panel }{{a, b}, {b, a}} {
		if v := onlyPeer(t, side.here); v.Fingerprint == side.there.fingerprint() {
			t.Fatal("the certificate should differ before the poll")
		}
		side.here.store.Poll(context.Background(), time.Now())
		if v := onlyPeer(t, side.here); !v.Online || v.NewFingerprint != "" || v.Fingerprint != side.there.fingerprint() {
			t.Fatalf("%+v", v)
		}
	}
}

func TestPeerWithAnotherKeyWaitsForTheAdministrator(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	pairPanels(t, a, b)
	old := onlyPeer(t, b)
	a.show(ownCertificate(t, newKey(t)))
	b.store.Poll(context.Background(), time.Now())
	v := onlyPeer(t, b)
	if v.Online || v.NewFingerprint != a.fingerprint() || v.Fingerprint != old.Fingerprint {
		t.Fatalf("a new key must not be trusted: %+v", v)
	}
	if _, _, online, changed := b.store.States(); online[0] || !changed[0] {
		t.Fatal("the alert engine should hear about it at once")
	}
	b.do(t, 409, "certChanged", "POST", "/api/v1/peers/"+v.ID+"/messages", `{"text":"hello"}`)

	path := "/api/v1/peers/" + v.ID + "/certificate"
	body := func(fingerprint, password string) string {
		return `{"fingerprint":"` + fingerprint + `","password":"` + password + `"}`
	}
	// The password was entered a moment ago, but this asks every time.
	b.do(t, 403, "wrongPassword", "POST", path, body(v.NewFingerprint, ""))
	b.do(t, 403, "wrongPassword", "POST", path, body(v.NewFingerprint, "guess"))
	if code, _ := stranger(t, b, "POST", path, body(v.NewFingerprint, testPassword), ""); code == 200 {
		t.Fatal("a stranger accepted a certificate")
	}
	b.do(t, 409, "certChanged", "POST", path, body(strings.Repeat("0", 64), testPassword)) // not the one shown
	b.do(t, 404, "notFound", "POST", "/api/v1/peers/none/certificate", body(v.NewFingerprint, testPassword))
	if got := onlyPeer(t, b); got.Fingerprint != old.Fingerprint || got.Online {
		t.Fatalf("changed without being accepted: %+v", got)
	}
	b.do(t, 200, "ok", "POST", path, body(v.NewFingerprint, testPassword))
	if got := onlyPeer(t, b); !got.Online || got.NewFingerprint != "" || got.Fingerprint != a.fingerprint() {
		t.Fatalf("after accepting: %+v", got)
	}
	b.do(t, 409, "certChanged", "POST", path, body(v.NewFingerprint, testPassword)) // nothing waits any more
	for _, e := range b.record.Recent("", 50) {
		if strings.Contains(e.Detail+e.Result, testPassword) {
			t.Fatal("the journal holds the password")
		}
	}
}

// Without unpairing first, pairing again replaces the record of the panel at the same address.
func TestPairingAgainReplacesTheOldRecord(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	pairPanels(t, a, b)
	a.show(ownCertificate(t, newKey(t)))
	b.store.Poll(context.Background(), time.Now())
	pairPanels(t, a, b)
	for _, p := range []*panel{a, b} {
		if v := onlyPeer(t, p); !v.Online || v.NewFingerprint != "" {
			t.Fatalf("%+v", v)
		}
	}
}

// A peer that does not answer can still be unpaired here.
func TestUnreachablePeerCanBeUnpaired(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	pairPanels(t, a, b)
	a.server.Close()
	b.do(t, 200, "ok", "DELETE", "/api/v1/peers/"+onlyPeer(t, b).ID, "")
	if v, _ := b.store.List(); len(v) != 0 {
		t.Fatalf("%+v", v)
	}
}

// Panels poll each other for months: a status check must not leave its connection open.
func TestPollingClosesItsConnections(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	pairPanels(t, a, b)
	before := a.open.Load()
	for range 5 {
		b.store.Poll(context.Background(), time.Now())
	}
	for range 100 {
		if a.open.Load() <= before {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%d connections before five polls, %d after", before, a.open.Load())
}

// The address "owohostctl url" prints ends in the login entry: pairing works with it, and the secret
// stays out of the operation history, which more people can read.
func TestPairingWithAPastedSignInAddress(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	b.do(t, 400, "wrongCode", "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`/k3f9x2ab","fingerprint":"`+a.fingerprint()+`","code":"AAAAAAAA"}`)
	b.do(t, 400, "invalid", "POST", "/api/v1/peers", `{"url":"http://127.0.0.1:1/k3f9x2ab","fingerprint":"`+a.fingerprint()+`","code":"AAAAAAAA"}`)
	body := a.do(t, 200, `"code"`, "POST", "/api/v1/peers/code", "")
	code := strings.Split(strings.Split(body, `"code":"`)[1], `"`)[0]
	b.do(t, 200, "t200", "POST", "/api/v1/peers", `{"url":"`+a.server.URL+`/k3f9x2ab","fingerprint":"`+a.fingerprint()+`","code":"`+code+`"}`)
	if v := onlyPeer(t, b); v.URL != a.server.URL {
		t.Fatal(v.URL)
	}
	recorded := false
	for _, e := range b.record.Recent("", 50) {
		if strings.Contains(e.Detail, "k3f9x2ab") {
			t.Fatal("the entry is in the history:", e.Detail)
		}
		recorded = recorded || e.Detail == a.server.URL
	}
	if !recorded {
		t.Fatal("the history does not say which panel")
	}
}
