package httpapi

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/textproto"
	"owohost/internal/alert"
	"owohost/internal/entry"
	"owohost/internal/groups"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/notes"
	"owohost/internal/paneltitle"
	"owohost/internal/power"
	"owohost/internal/update"
	"strconv"
	"strings"
	"testing"
	"time"
)

type stub struct{ applied []string }

func (s *stub) Read(context.Context) ([]inventory.Machine, string) {
	return []inventory.Machine{{ID: "1", Name: "prod", Power: "poweredOn"}}, "connected"
}
func (s *stub) PowerState(context.Context, string) (string, string) { return "poweredOn", "" }
func (s *stub) Power(_ context.Context, _ inventory.Machine, action string) string {
	s.applied = append(s.applied, action)
	return ""
}

func TestLoginProtectsReadsAndWrites(t *testing.T) {
	gate := testGate()
	machine := &stub{}
	monitor := inventory.New("mock", machine)
	monitor.Refresh(context.Background())
	operations := power.New(machine, []string{"prod"})
	record := journal.Open("")
	memo, _ := notes.Open("")
	mux := http.NewServeMux()
	folders, err := groups.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	Register(mux, monitor, operations, memo, folders)
	RegisterGroups(mux, monitor, folders, record)
	RegisterPower(mux, monitor, operations, record)
	RegisterOperations(mux, record)
	RegisterNotes(mux, monitor, memo)
	manager := alert.NewManager("", "test-host", nil, func(time.Time) alert.Inputs { return alert.Inputs{} })
	RegisterAlerts(mux, manager)
	emails, _ := alert.OpenEmailStore("")
	RegisterEmail(mux, manager, emails, record)
	RegisterSettings(mux, false)
	titles, _ := paneltitle.Open(t.TempDir())
	RegisterTitle(mux, titles, record)
	relay := localRelay(t)
	RegisterUpdate(mux, update.New(update.Options{DataDir: t.TempDir(), Exe: "owohost"}), record, func() { t.Error("a refused install must not restart the panel") })
	server := httptest.NewServer(Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	call := func(method, path, body string, header ...string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		for i := 0; i < len(header); i += 2 {
			if header[i] == "Host" {
				req.Host = header[i+1]
			}
			req.Header.Set(header[i], header[i+1])
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(data)
	}
	expect := func(status int, contains, method, path, body string, header ...string) {
		t.Helper()
		got, data := call(method, path, body, header...)
		if got != status || !strings.Contains(data, contains) {
			t.Fatalf("%s %s: %d %s", method, path, got, data)
		}
	}
	const powerPath = "/api/v1/vms/1/power"
	shutdown := `{"action":"shutdown","confirm":"prod"}`

	expect(401, "loginRequired", "GET", "/api/v1/inventory", "")
	expect(401, "loginRequired", "POST", powerPath, shutdown)
	expect(401, "loginRequired", "GET", "/api/v1/operations", "")
	expect(401, "loginRequired", "PUT", "/api/v1/vms/1/note", `{"text":"x"}`)
	expect(401, "loginRequired", "GET", "/api/v1/update", "")
	expect(401, "loginRequired", "GET", "/api/v1/alerts", "")
	expect(401, "loginRequired", "GET", "/api/v1/alerts/email", "")
	expect(401, "loginRequired", "PUT", "/api/v1/alerts/email", `{}`)
	expect(401, "loginRequired", "POST", "/api/v1/alerts/email/test", `{}`)
	expect(401, "loginRequired", "POST", "/api/v1/alerts/test", "")
	expect(401, "loginRequired", "POST", "/api/v1/update/install", `{"version":"v9.9.9"}`)
	// The title is shown on the login page, so it can be read, but not changed, before login.
	expect(200, `"title":""`, "GET", "/api/v1/title", "")
	expect(401, "loginRequired", "PUT", "/api/v1/title", `{"title":"evil"}`)
	expect(401, "wrongPassword", "POST", "/api/v1/login", `{"user":"alice","password":"guess"}`)
	expect(403, "notAllowed", "POST", "/api/v1/login", `{"user":"bob","password":"`+testPassword+`"}`)
	expect(401, "wrongPassword", "POST", "/api/v1/login", `{"password":"`+testPassword+`"}`)
	expect(403, "", "POST", "/api/v1/login", signIn, "Sec-Fetch-Site", "cross-site")
	expect(200, `"authenticated":false`, "GET", "/api/v1/session", "")
	expect(200, `"name":"alice"`, "POST", "/api/v1/login", signIn)
	expect(200, `"super":true`, "GET", "/api/v1/session", "")
	expect(200, `"protected":true`, "GET", "/api/v1/inventory", "")
	expect(421, "", "GET", "/api/v1/inventory", "", "Host", "attacker.example")
	expect(403, "", "POST", powerPath, shutdown, "Sec-Fetch-Site", "cross-site")
	expect(403, "", "POST", powerPath, shutdown, "Origin", "https://attacker.example")
	expect(400, "confirmRequired", "POST", powerPath, `{"action":"shutdown"}`)
	expect(404, "notFound", "POST", "/api/v1/vms/2/power", shutdown)
	if len(machine.applied) != 0 {
		t.Fatal("a refused request reached the machine", machine.applied)
	}
	expect(200, "ok", "POST", powerPath, shutdown)

	// Title: changed once signed in, checked, refused across sites, and in the journal.
	expect(403, "", "PUT", "/api/v1/title", `{"title":"x"}`, "Sec-Fetch-Site", "cross-site")
	expect(400, "invalidTitle", "PUT", "/api/v1/title", `{"title":"two\nlines"}`)
	expect(200, `"title":"生产机"`, "PUT", "/api/v1/title", `{"title":"  生产机 "}`)
	expect(200, `"title":"生产机"`, "GET", "/api/v1/title", "")
	if titles.Get() != "生产机" {
		t.Fatal(titles.Get())
	}

	// Notes: writable once signed in, limited in length, and refused across sites.
	expect(200, "ok", "PUT", "/api/v1/vms/1/note", `{"text":" production "}`)
	expect(200, `"note":"production"`, "GET", "/api/v1/inventory", "")
	expect(400, "tooLong", "PUT", "/api/v1/vms/1/note", `{"text":"`+strings.Repeat("x", 201)+`"}`)
	expect(404, "notFound", "PUT", "/api/v1/vms/9/note", `{"text":"x"}`)
	expect(403, "", "PUT", "/api/v1/vms/1/note", `{"text":"x"}`, "Sec-Fetch-Site", "cross-site")

	// Alerts: readable once signed in; a test with no channels has nothing to send.
	expect(200, `"schemaVersion":1`, "GET", "/api/v1/alerts", "")
	expect(200, `"results":[]`, "POST", "/api/v1/alerts/test", "")
	expect(403, "", "POST", "/api/v1/alerts/test", "", "Sec-Fetch-Site", "cross-site")

	// Mail settings: the password goes in and never comes back out.
	form := func(extra string) string {
		return `{"enabled":true,"host":"127.0.0.1","port":` + relay + `,"security":"none","username":"","from":"owohost@example.com","to":["ops@example.com"]` + extra + `}`
	}
	expect(200, `"editable":true`, "GET", "/api/v1/alerts/email", "")
	expect(400, "端口", "PUT", "/api/v1/alerts/email", strings.Replace(form(""), `"port":`+relay, `"port":0`, 1))
	expect(403, "", "PUT", "/api/v1/alerts/email", form(""), "Sec-Fetch-Site", "cross-site")
	expect(200, `"passwordSet":false`, "PUT", "/api/v1/alerts/email", form(""))
	// A login must not cross the network unencrypted (a local relay on this machine is the exception).
	remote := strings.NewReplacer(`"host":"127.0.0.1"`, `"host":"smtp.example.com"`, `"username":""`, `"username":"me"`).Replace(form(`,"password":"hunter2"`))
	expect(400, "不加密", "PUT", "/api/v1/alerts/email", remote)
	if emails.Get().Host != "127.0.0.1" || emails.Get().Password != "" {
		t.Fatal("a refused form must change nothing")
	}
	// A password with a user, over an encrypted setting, is stored but not shown.
	secured := strings.NewReplacer(`"security":"none"`, `"security":"starttls"`, `"username":""`, `"username":"me"`).Replace(form(`,"password":"hunter2-secret"`))
	expect(200, `"passwordSet":true`, "PUT", "/api/v1/alerts/email", secured)
	if _, body := call("GET", "/api/v1/alerts/email", ""); strings.Contains(body, "hunter2") || strings.Contains(body, `"password"`) {
		t.Fatal("the password must never be sent back: " + body)
	}
	if stored := emails.Get(); stored.Password != "hunter2-secret" || stored.Username != "me" {
		t.Fatalf("%+v", stored)
	}
	// The history tells where mail goes from now on, and nothing secret.
	if e := record.Recent("", 1)[0]; e.VM != "email" || e.Action != "save" || e.Detail != "127.0.0.1:"+relay || strings.Contains(fmt.Sprint(e), "hunter2") {
		t.Fatalf("%+v", e)
	}
	// Leaving the field empty keeps it; the box to clear it removes it.
	keep := strings.Replace(secured, `,"password":"hunter2-secret"`, "", 1)
	expect(200, `"passwordSet":true`, "PUT", "/api/v1/alerts/email", keep)
	if emails.Get().Password != "hunter2-secret" {
		t.Fatal("an empty password field must keep the stored one")
	}
	// The stored password stays with its server: another one needs it typed again, to save and to test.
	elsewhere := strings.Replace(keep, `"host":"127.0.0.1"`, `"host":"localhost"`, 1)
	expect(400, "passwordNeeded", "PUT", "/api/v1/alerts/email", elsewhere)
	expect(400, "passwordNeeded", "POST", "/api/v1/alerts/email/test", elsewhere)
	if emails.Get().Host != "127.0.0.1" {
		t.Fatal("a refused form must change nothing")
	}
	unsecured := strings.NewReplacer(`"security":"starttls"`, `"security":"none"`, `"username":"me"`, `"username":""`).Replace(keep)
	expect(200, `"passwordSet":false`, "PUT", "/api/v1/alerts/email", strings.Replace(unsecured, `}`, `,"clearPassword":true}`, 1))
	// Test mail goes out with what is on the screen, and says so when it cannot.
	expect(200, `"ok":true`, "POST", "/api/v1/alerts/email/test", form(""))
	expect(429, "tooSoon", "POST", "/api/v1/alerts/email/test", form(""))
	expect(403, "", "POST", "/api/v1/alerts/email/test", form(""), "Sec-Fetch-Site", "cross-site")

	// Updates: status is readable, installing a version nobody checked is refused and recorded.
	expect(200, `"schemaVersion":1`, "GET", "/api/v1/update", "")
	expect(200, `"available":false`, "POST", "/api/v1/update/check", "")
	expect(409, "stale", "POST", "/api/v1/update/install", `{"version":"v9.9.9"}`)
	expect(400, "invalid", "POST", "/api/v1/update/install", `{}`)
	expect(403, "", "POST", "/api/v1/update/install", `{"version":"v9.9.9"}`, "Sec-Fetch-Site", "cross-site")

	// The journal saw the failed login, the refused shutdown and the real one, and nothing secret.
	_, log := call("GET", "/api/v1/operations", "")
	for _, want := range []string{`"kind":"settings"`, `"action":"save"`, `"action":"test"`, `"kind":"update"`, `"result":"stale"`, `"result":"wrongPassword"`, `"kind":"login"`, `"result":"confirmRequired"`, `"action":"shutdown"`, `"vm":"prod"`, `"user":"alice"`, `"result":"notAllowed"`} {
		if !strings.Contains(log, want) {
			t.Fatalf("journal lacks %s: %s", want, log)
		}
	}
	if strings.Contains(log, "long enough password") || strings.Contains(log, "guess") {
		t.Fatal("the journal must not hold passwords: " + log)
	}
	if _, one := call("GET", "/api/v1/operations?vm=1", ""); strings.Contains(one, `"kind":"login"`) {
		t.Fatal("a per-VM view must not list logins: " + one)
	}
	expect(200, "", "POST", "/api/v1/logout", "")
	expect(401, "loginRequired", "GET", "/api/v1/inventory", "")
	if len(machine.applied) != 1 || machine.applied[0] != "shutdown" {
		t.Fatal(machine.applied)
	}
}

// localRelay accepts any mail on a loopback port, so test mail has somewhere to go.
func localRelay(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(10 * time.Second))
				c.Write([]byte("220 relay ready\r\n"))
				r := textproto.NewReader(bufio.NewReader(c))
				for {
					line, err := r.ReadLine()
					if err != nil {
						return
					}
					switch strings.ToUpper(strings.Fields(line + " x")[0]) {
					case "EHLO", "HELO":
						c.Write([]byte("250 relay\r\n"))
					case "DATA":
						c.Write([]byte("354 go on\r\n"))
						r.ReadDotBytes()
						c.Write([]byte("250 queued\r\n"))
					case "QUIT":
						c.Write([]byte("221 bye\r\n"))
						return
					default:
						c.Write([]byte("250 ok\r\n"))
					}
				}
			}()
		}
	}()
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
}
