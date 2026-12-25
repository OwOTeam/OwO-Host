package httpapi

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"owohost/internal/entry"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/vnc"

	"github.com/coder/websocket"
)

type consoleMachines struct{}

func (consoleMachines) Read(context.Context) ([]inventory.Machine, string) {
	return []inventory.Machine{
		{ID: "on", Name: "lab", Power: "poweredOn"},
		{ID: "off", Name: "plain", Power: "poweredOn"},
		{ID: "stopped", Name: "stopped", Power: "poweredOff"},
		{ID: "badpw", Name: "badpw", Power: "poweredOn"},
	}, "connected"
}

type fakeConsole struct {
	port           int
	password, code string
}

type fakeConsoles map[string]fakeConsole

func (f fakeConsoles) ConsolePointer(id string) bool { return id == "on" }

func (f fakeConsoles) Console(id string) (int, string, string) {
	c, ok := f[id]
	if !ok {
		return 0, "", "notFound"
	}
	return c.port, c.password, c.code
}

// vncServer asks for secret, answers the ClientInit with "INIT" and then echoes.
func vncServer(t *testing.T, secret string) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				io.WriteString(conn, "RFB 003.008\n")
				buf := make([]byte, 12)
				io.ReadFull(conn, buf)
				conn.Write([]byte{1, 2})
				io.ReadFull(conn, buf[:1])
				challenge := [16]byte{1, 2, 3}
				conn.Write(challenge[:])
				answer := make([]byte, 16)
				io.ReadFull(conn, answer)
				if string(answer) != string(vnc.Response(secret, challenge)) {
					return // VMware hangs up on a wrong password
				}
				binary.Write(conn, binary.BigEndian, uint32(0))
				io.ReadFull(conn, buf[:1])
				io.WriteString(conn, "INIT")
				io.Copy(conn, conn)
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func TestConsoleRelaysVNCForSignedInBrowsersOnly(t *testing.T) {
	gate := testGate()
	record := journal.Open("")
	monitor := inventory.New("mock", consoleMachines{})
	monitor.Refresh(context.Background())
	port := vncServer(t, "Pa55word")
	consoles := fakeConsoles{
		"on":      {port, "Pa55word", ""},
		"off":     {0, "", "consoleOff"},
		"stopped": {port, "Pa55word", ""},
		"badpw":   {port, "wrong", ""},
	}
	asked := ""
	resize := func(_ context.Context, path string, width, height int) string {
		asked = fmt.Sprintf("%s %dx%d", path, width, height)
		if width == 1024 {
			return "noTools"
		}
		return ""
	}
	mux := http.NewServeMux()
	RegisterConsole(mux, &Console{Machines: monitor, Consoles: consoles, Resize: resize, Record: record, Check: 20 * time.Millisecond})
	server := httptest.NewServer(Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	admin := &http.Client{Jar: jar}
	if res, err := admin.Post(server.URL+"/api/v1/login", "", strings.NewReader(signIn)); err != nil || res.StatusCode != 200 {
		t.Fatal("login", err)
	}
	status := func(id string) (int, map[string]any) {
		res, err := admin.Get(server.URL + "/api/v1/vms/" + id + "/console")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	if code, body := status("on"); code != 200 || body["enabled"] != true || body["running"] != true || body["pointer"] != true {
		t.Fatalf("%d %v", code, body)
	}
	if code, body := status("off"); code != 200 || body["enabled"] != false || body["pointer"] != false {
		t.Fatalf("%d %v", code, body)
	}
	if code, _ := status("missing"); code != 404 {
		t.Fatal(code)
	}

	size := func(client *http.Client, id, body, site string) int {
		req, _ := http.NewRequest("PUT", server.URL+"/api/v1/vms/"+id+"/console/size", strings.NewReader(body))
		req.Header.Set("Sec-Fetch-Site", site)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for _, tc := range []struct {
		client         *http.Client
		id, body, site string
		want           int
	}{
		{http.DefaultClient, "on", `{"width":1280,"height":720}`, "same-origin", 401},
		{admin, "on", `{"width":1280,"height":720}`, "cross-site", 403},
		{admin, "on", `{"width":100,"height":720}`, "same-origin", 400},
		{admin, "on", `{"width":1280,"height":99999}`, "same-origin", 400},
		{admin, "stopped", `{"width":1280,"height":720}`, "same-origin", 409},
		{admin, "missing", `{"width":1280,"height":720}`, "same-origin", 404},
	} {
		if got := size(tc.client, tc.id, tc.body, tc.site); got != tc.want || asked != "" {
			t.Errorf("%s %s %s: %d, want %d; asked %q", tc.id, tc.body, tc.site, got, tc.want, asked)
		}
	}
	if got := size(admin, "on", `{"width":1024,"height":768}`, "same-origin"); got != 409 {
		t.Error("a guest without VMware Tools:", got)
	}
	if got := size(admin, "on", `{"width":1280,"height":720}`, "same-origin"); got != 200 || !strings.HasSuffix(asked, " 1280x720") {
		t.Error(got, asked)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	wsURL := func(id string) string {
		return "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/vms/" + id + "/console/ws"
	}
	same := http.Header{"Origin": {server.URL}}
	dial := func(id string, client *http.Client, header http.Header) (*websocket.Conn, int) {
		conn, res, err := websocket.Dial(ctx, wsURL(id), &websocket.DialOptions{HTTPClient: client, HTTPHeader: header})
		if err != nil {
			if res == nil {
				t.Fatal(err)
			}
			return nil, res.StatusCode
		}
		return conn, 101
	}
	if _, code := dial("on", http.DefaultClient, same); code != 401 {
		t.Fatal("no login, no console:", code)
	}
	if _, code := dial("on", admin, http.Header{"Origin": {"https://attacker.example"}}); code != 403 {
		t.Fatal("a cross-site upgrade must be refused:", code)
	}
	for id, want := range map[string]int{"off": 409, "stopped": 409, "badpw": 502, "missing": 404} {
		if _, code := dial(id, admin, same); code != want {
			t.Errorf("%s: %d, want %d", id, code, want)
		}
	}

	conn, code := dial("on", admin, same)
	if code != 101 {
		t.Fatal(code)
	}
	// The browser's side of the handshake, as noVNC does it: no password asked.
	browser := websocket.NetConn(ctx, conn, websocket.MessageBinary)
	version := make([]byte, 12)
	io.ReadFull(browser, version)
	io.WriteString(browser, "RFB 003.008\n")
	types := make([]byte, 2)
	io.ReadFull(browser, types)
	if types[1] != 1 {
		t.Fatalf("security types %v", types)
	}
	browser.Write([]byte{1})
	var result uint32
	binary.Read(browser, binary.BigEndian, &result)
	browser.Write([]byte{1}) // ClientInit
	got := make([]byte, 8)
	browser.Write([]byte("ping"))
	if _, err := io.ReadFull(browser, got); err != nil || string(got) != "INITping" {
		t.Fatalf("relay read %q, %v", got, err)
	}

	// Signing out ends the console.
	admin.Post(server.URL+"/api/v1/logout", "", nil)
	if _, err := io.ReadFull(browser, got); err == nil {
		t.Fatal("the console stayed open after signing out")
	}
	deadline := time.Now().Add(2 * time.Second)
	var opened, closed, refused bool
	for time.Now().Before(deadline) && !closed {
		opened, closed, refused = false, false, false
		for _, e := range record.Recent("", 50) {
			opened = opened || (e.Action == "console" && e.VM == "lab" && e.Result == "ok" && e.User == "alice")
			closed = closed || (e.Action == "consoleClose" && e.VM == "lab" && e.Result == "signedOut")
			refused = refused || (e.Action == "console" && e.VM == "badpw" && e.Result == "authFailed")
			if strings.Contains(e.Detail, "Pa55word") {
				t.Fatal("the password is in the journal")
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !opened || !closed || !refused {
		t.Fatalf("opened %v, closed %v, refused %v: %+v", opened, closed, refused, record.Recent("", 50))
	}
}
