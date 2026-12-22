package httpapi

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"owohost/internal/access"
	"owohost/internal/auth"
	"owohost/internal/entry"
	"owohost/internal/host"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/monitor"

	"github.com/coder/websocket"
)

// from sends one request as if it came from client; token is a session cookie, "" for none.
func from(h http.Handler, client, token, method, path, body string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host, r.RemoteAddr = "panel.lan:8780", net.JoinHostPort(client, "50000")
	if token != "" {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	}
	for i := 0; i < len(header); i += 2 {
		if header[i] == "Host" {
			r.Host = header[i+1]
		}
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func sessionOf(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			return c.Value
		}
	}
	t.Fatalf("no session: %d %s", w.Code, w.Body)
	return ""
}

// Browsers send the cookie to every port of the panel's address, so a VM's web page published there
// can read it. It must be worthless anywhere else, and trying it must not sign the owner out.
func TestAStolenCookieDoesNotWorkFromAnotherAddress(t *testing.T) {
	mux := http.NewServeMux()
	record := journal.Open("")
	RegisterOperations(mux, record)
	h := Secure(mux, testGate(), noGroups(), entry.Off(), []string{"panel.lan"}, record)
	token := sessionOf(t, from(h, "192.168.1.20", "", "POST", "/api/v1/login", signIn))

	for _, call := range [][3]string{{"GET", "/api/v1/operations", ""}, {"POST", "/api/v1/elevate", `{"password":"` + testPassword + `"}`}, {"POST", "/api/v1/logout", ""}} {
		if w := from(h, "192.168.1.66", token, call[0], call[1], call[2]); w.Code != 401 || !strings.Contains(w.Body.String(), "loginRequired") {
			t.Errorf("%s from another address: %d %s", call[1], w.Code, w.Body)
		}
	}
	if w := from(h, "192.168.1.66", token, "GET", "/api/v1/session", ""); !strings.Contains(w.Body.String(), `"authenticated":false`) {
		t.Error("another address sees a session:", w.Body)
	}
	if w := from(h, "192.168.1.20", token, "GET", "/api/v1/operations", ""); w.Code != 200 {
		t.Fatal("the owner was signed out:", w.Code)
	}
	local := sessionOf(t, from(h, "127.0.0.1", "", "POST", "/api/v1/login", signIn))
	if w := from(h, "::1", local, "GET", "/api/v1/operations", ""); w.Code != 200 {
		t.Fatal("localhost over IPv6:", w.Code)
	}
}

func TestEveryAnswerCarriesTheSecurityHeaders(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "the page") })
	door, err := entry.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := Secure(mux, testGate(), noGroups(), door, []string{"panel.lan"}, nil)
	pass := []string{"Cookie", entryCookie + "=" + door.Token()}
	for what, w := range map[string]*httptest.ResponseRecorder{
		"page":          from(h, "10.0.0.2", "", "GET", "/", "", pass...),
		"api":           from(h, "10.0.0.2", "", "GET", "/api/v1/session", "", pass...),
		"signed out":    from(h, "10.0.0.2", "", "GET", "/api/v1/inventory", "", pass...),
		"entry":         from(h, "10.0.0.2", "", "GET", "/"+door.Path(), ""),
		"without entry": from(h, "10.0.0.2", "", "GET", "/", ""),
		"unknown host":  from(h, "10.0.0.2", "", "GET", "/", "", "Host", "attacker.example"),
		"peer":          from(h, "10.0.0.2", "", "GET", "/peer/v1/status", ""),
	} {
		got := w.Result().Header
		if got.Get("X-Frame-Options") != "DENY" || got.Get("X-Content-Type-Options") != "nosniff" || got.Get("Referrer-Policy") != "no-referrer" ||
			!strings.Contains(got.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Errorf("%s: %d %v", what, w.Code, got)
		}
	}
}

// Only the entry tells that a panel is here, also when it is opened under a name the panel does not know.
func TestAScanFindsAnEmptyServer(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "the page") })
	mux.HandleFunc("GET /peer/v1/status", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	door, _ := entry.Open(t.TempDir())
	h := Secure(mux, testGate(), noGroups(), door, []string{"panel.lan"}, nil)
	empty := from(h, "10.0.0.2", "", "GET", "/nothing", "")
	for _, w := range []*httptest.ResponseRecorder{
		from(h, "10.0.0.2", "", "GET", "/", "", "Host", "attacker.example"),
		from(h, "10.0.0.2", "", "GET", "/peer//v1/status", ""),
		from(h, "10.0.0.2", "", "GET", "/peer/v1/../v1/status", ""),
	} {
		if w.Code != 404 || w.Body.String() != empty.Body.String() || w.Header().Get("Location") != "" {
			t.Errorf("%d %q %v", w.Code, w.Body, w.Header())
		}
	}
	if w := from(h, "10.0.0.2", "", "GET", "/"+door.Path(), "", "Host", "new.lan"); w.Code != 421 || !strings.Contains(w.Body.String(), "config host add new.lan") {
		t.Errorf("the entry under an unknown name: %d %s", w.Code, w.Body)
	}
}

func TestAFloodOfRefusedLoginsIsOneEntryPerLockout(t *testing.T) {
	record := journal.Open("")
	record.Add(journal.Entry{Kind: "power", Action: "off", Result: "ok"})
	h := Secure(http.NewServeMux(), testGate(), noGroups(), entry.Off(), []string{"panel.lan"}, record)
	for range 600 {
		from(h, "10.0.0.66", "", "POST", "/api/v1/login", `{"user":"alice","password":"guess"}`)
	}
	results := map[string]int{}
	for _, e := range record.Recent("", 500) {
		results[e.Result]++
	}
	if results["ok"] != 1 || results["wrongPassword"] != 5 || results["locked"] != 1 {
		t.Fatalf("%v", results)
	}
}

// Without a session an unfinished body is given up; a signed-in upload may pause.
func TestUnfinishedBodiesEndWithoutASession(t *testing.T) {
	defer func(d time.Duration) { bodyWait = d }(bodyWait)
	bodyWait = 200 * time.Millisecond
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/images/{name}", func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error("the upload was cut:", err)
		}
		reply(w, 200, map[string]int{"size": len(data)})
	})
	server := httptest.NewServer(Secure(mux, testGate(), noGroups(), entry.Off(), []string{"127.0.0.1"}, nil))
	defer server.Close()
	res, err := http.Post(server.URL+"/api/v1/login", "", strings.NewReader(signIn))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	send := func(path, cookie string) net.Conn {
		conn, err := net.Dial("tcp", server.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(conn, "PUT "+path+" HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Length: 10\r\n"+cookie+"\r\nhello")
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		return conn
	}
	anonymous := send("/nothing-here", "")
	defer anonymous.Close()
	if _, err := io.ReadAll(anonymous); err != nil {
		t.Fatal("an unfinished body without a session keeps its connection:", err)
	}
	upload := send("/api/v1/images/x.iso", "Cookie: "+res.Header.Get("Set-Cookie")+"\r\n")
	defer upload.Close()
	time.Sleep(3 * bodyWait)
	io.WriteString(upload, "world")
	answer, err := http.ReadResponse(bufio.NewReader(upload), nil)
	if err != nil || answer.StatusCode != 200 {
		t.Fatalf("a slow upload: %v %v", answer, err)
	}
}

// changing is a host whose accounts change while they are signed in.
type changing struct {
	mu    sync.Mutex
	users map[string]auth.Account
}

func (c *changing) set(a auth.Account) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.users[a.Name] = a
}

func (c *changing) Verify(ctx context.Context, name, _ string) (auth.Account, error) {
	return c.Lookup(ctx, name)
}

func (c *changing) Lookup(_ context.Context, name string) (auth.Account, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, ok := c.users[name]
	if !ok {
		return auth.Account{}, auth.ErrNoAccount
	}
	return a, nil
}

// What is open ends soon after its user loses the permission for it, though they stay signed in.
func TestOpenStreamsEndWithTheirPermission(t *testing.T) {
	defer func(d time.Duration) { recheck = d }(recheck)
	recheck = 20 * time.Millisecond
	policy := noGroups()
	grant := func(monitorLevel, vms access.Level) {
		t.Helper()
		if _, err := policy.Save(access.Policy{Groups: []access.Group{{Name: "ops", Users: []string{"bob"}, Permissions: map[access.Section]access.Level{access.Monitor: monitorLevel, access.VMs: vms}}}}); err != nil {
			t.Fatal(err)
		}
	}
	grant(access.View, access.Operate)
	gate := auth.NewGate(testAccounts{}, func(a auth.Account) bool { return policy.Get().MaySignIn(a) })
	machines := inventory.New("mock", consoleMachines{})
	machines.Refresh(context.Background())
	record := journal.Open("")
	mux := http.NewServeMux()
	RegisterHost(mux, monitor.New(host.Identity{}))
	RegisterConsole(mux, &Console{Machines: machines, Consoles: fakeConsoles{"on": {vncServer(t, "Pa55word"), "Pa55word", ""}}, Record: record})
	server := httptest.NewServer(Secure(mux, gate, policy, entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	bob := &http.Client{Jar: jar}
	login := func() {
		t.Helper()
		if res, err := bob.Post(server.URL+"/api/v1/login", "", strings.NewReader(`{"user":"bob","password":"`+testPassword+`"}`)); err != nil || res.StatusCode != 200 {
			t.Fatal("login", err)
		}
	}
	login()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/api/v1/vms/on/console/ws", &websocket.DialOptions{HTTPClient: bob})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	// The browser's side of the handshake, up to the first bytes of the screen.
	console := websocket.NetConn(ctx, conn, websocket.MessageBinary)
	io.ReadFull(console, make([]byte, 12))
	io.WriteString(console, "RFB 003.008\n")
	io.ReadFull(console, make([]byte, 2))
	console.Write([]byte{1})
	io.ReadFull(console, make([]byte, 4))
	console.Write([]byte{1})
	if _, err := io.ReadFull(console, make([]byte, 4)); err != nil {
		t.Fatal(err)
	}
	events := func() io.ReadCloser {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/v1/host/events", nil)
		res, err := bob.Do(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatal("events", err)
		}
		return res.Body
	}
	ended := func(r io.Reader) bool {
		done := make(chan struct{})
		go func() { io.Copy(io.Discard, r); close(done) }()
		select {
		case <-done:
			return true
		case <-time.After(300 * time.Millisecond):
			return false
		}
	}
	stream := events()
	grant(access.View, access.View) // console no longer, monitoring still
	if !ended(console) {
		t.Error("the console outlives the permission")
	}
	if ended(stream) {
		t.Error("the stream ended though it is still allowed")
	}
	stream = events()
	grant(access.None, access.View)
	if !ended(stream) {
		t.Error("the stream outlives the permission")
	}
	grant(access.View, access.None)
	stream = events()
	bob.Post(server.URL+"/api/v1/logout", "", nil)
	if !ended(stream) {
		t.Error("the stream outlives the session")
	}
}

// Out of sudo but still in a permission group: signed in, but no longer the owner of a terminal.
func TestTerminalsNeedASuperUserThroughout(t *testing.T) {
	users := &changing{users: map[string]auth.Account{}}
	users.set(auth.Account{Name: "carol", Super: true})
	gate := auth.NewGate(users, func(auth.Account) bool { return true })
	token, _, err := gate.Login(context.Background(), "10.0.0.2", "carol", "x")
	if err != nil {
		t.Fatal(err)
	}
	mayKeep := TerminalOwner(gate)
	if !mayKeep(token) {
		t.Fatal("a super user keeps the terminal")
	}
	users.set(auth.Account{Name: "carol", Groups: []string{"ops"}})
	gate.Refresh(context.Background())
	if _, ok := gate.Session(token, "10.0.0.2"); !ok || mayKeep(token) {
		t.Fatal("the terminal outlives the membership of sudo")
	}
	if mayKeep("nobody") {
		t.Fatal("a terminal without a session")
	}
}
