package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"owohost/internal/hostadmin"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"owohost/internal/access"
	"owohost/internal/alert"
	"owohost/internal/auth"
	"owohost/internal/entry"
	"owohost/internal/journal"
)

// heldPanel serves the permission groups to accounts a test can change. do sends a whole request;
// hold sends all but the last byte of the body, and finish the rest.
type heldPanel struct {
	*httptest.Server
	t      *testing.T
	gate   *auth.Gate
	policy *access.Store
	users  *changing
	begun  chan struct{} // told when the first part of a body has reached the panel
	asked  chan string   // the changes that reached the root helper
}

// helper stands in for the root helper; bob is in the system group ops.
func (p *heldPanel) helper() (socket string) {
	socket, p.asked = filepath.Join(p.t.TempDir(), "helper.sock"), make(chan string, 10)
	ln, err := net.Listen("unix", socket)
	if err != nil {
		p.t.Fatal(err)
	}
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			p.asked <- r.URL.Path
		}
		w.Write([]byte(`{"users":[{"name":"bob","groups":["ops"]}]}`))
	})}
	go s.Serve(ln)
	p.t.Cleanup(func() { s.Close() })
	return socket
}

type begunBody struct {
	io.ReadCloser
	once  sync.Once
	begun chan struct{}
}

func (b *begunBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.once.Do(func() { b.begun <- struct{}{} })
	return n, err
}

func newHeldPanel(t *testing.T) *heldPanel {
	p := &heldPanel{t: t, begun: make(chan struct{}, 100), users: &changing{users: map[string]auth.Account{}}, policy: noGroups()}
	p.gate = auth.NewGate(p.users, func(a auth.Account) bool { return p.policy.Get().MaySignIn(a) })
	p.gate.Refusal = 0
	record, mux := journal.Open(""), http.NewServeMux()
	RegisterAccess(mux, p.gate, p.policy, nil, record)
	RegisterAdmin(mux, NewAdmin(p.gate, p.policy, record, hostadmin.NewClient(p.helper())))
	mux.HandleFunc("PUT /api/v1/images/{name}", func(w http.ResponseWriter, r *http.Request) {
		_, err := io.Copy(io.Discard, r.Body)
		fmt.Fprint(w, err)
	})
	secured := Secure(mux, p.gate, p.policy, entry.Off(), []string{"127.0.0.1"}, record)
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = &begunBody{ReadCloser: r.Body, begun: p.begun}
		secured.ServeHTTP(w, r)
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *heldPanel) signIn(name string) *http.Client {
	p.t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	for _, path := range []string{"login", "elevate"} {
		if code, body := p.do(c, "POST", "/api/v1/"+path, `{"user":"`+name+`","password":"x"}`); code != 200 {
			p.t.Fatal(path, code, body)
		}
	}
	return c
}

func (p *heldPanel) do(c *http.Client, method, path, body string) (int, string) {
	p.t.Helper()
	req, _ := http.NewRequest(method, p.URL+path, strings.NewReader(body))
	res, err := c.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(data)
}

func (p *heldPanel) hold(c *http.Client, method, path, body string) (finish func() (int, string)) {
	r, w := io.Pipe()
	type answer struct {
		code int
		body string
	}
	done := make(chan answer, 1)
	req, _ := http.NewRequest(method, p.URL+path, r)
	go func() {
		res, err := c.Do(req)
		if err != nil {
			done <- answer{0, err.Error()}
			return
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		done <- answer{res.StatusCode, string(data)}
	}()
	for len(p.begun) > 0 { // left by requests sent whole
		<-p.begun
	}
	w.Write([]byte(body[:len(body)-1]))
	select {
	case <-p.begun:
	case <-time.After(5 * time.Second):
		p.t.Fatal("the panel does not read the request")
	}
	return func() (int, string) {
		go func() { w.Write([]byte(body[len(body)-1:])); w.Close() }()
		a := <-done
		return a.code, a.body
	}
}

// Whoever loses their rights must not get them back by finishing a request begun before.
func TestARequestBegunBeforeRightsWereTakenDoesNothing(t *testing.T) {
	grant := `{"groups":[{"name":"ops","users":["mallory"],"systemGroups":[],"permissions":{"system":"manage"}}]}`
	mallory := auth.Account{Name: "mallory", Groups: []string{"sudo"}, Super: true, Mark: "old"}
	for name, after := range map[string]*auth.Account{
		"removed from sudo": {Name: "mallory", Mark: "old"},
		"a new password":    {Name: "mallory", Groups: []string{"sudo"}, Super: true, Mark: "new"},
		"locked":            nil,
	} {
		t.Run(name, func(t *testing.T) {
			p := newHeldPanel(t)
			p.users.set(mallory)
			c := p.signIn("mallory")
			finish := p.hold(c, "PUT", "/api/v1/access", grant)
			upload := p.hold(c, "PUT", "/api/v1/images/x.iso", "content")
			if after == nil {
				p.users.mu.Lock()
				delete(p.users.users, "mallory")
				p.users.mu.Unlock()
			} else {
				p.users.set(*after)
			}
			p.gate.Refresh(context.Background())
			code, body := finish()
			_, uploaded := upload()
			if code == 200 || len(p.policy.Get().Groups) != 0 {
				t.Error(code, body)
			}
			if !strings.Contains(uploaded, errSignedOut.Error()) {
				t.Error("the upload went on:", uploaded)
			}
		})
	}
	// The control: nothing was taken, so the same request held just as long is done.
	p := newHeldPanel(t)
	p.users.set(mallory)
	finish := p.hold(p.signIn("mallory"), "PUT", "/api/v1/access", grant)
	p.gate.Refresh(context.Background())
	if code, body := finish(); code != 200 || len(p.policy.Get().Groups) != 1 {
		t.Fatal(code, body)
	}
}

// Someone who was a super user when the request began, and still signs in through a permission group,
// is an ordinary user when the rest arrives.
func TestARequestBegunAsASuperUserEndsAsWhatIsLeft(t *testing.T) {
	for _, change := range []struct{ method, path, body string }{
		{"POST", "/accounts/groups/ops/members", `{"user":"mallory","member":true}`},
		{"PUT", "/accounts/users/bob/password", `{"password":"chosen by mallory"}`},
		{"PUT", "/accounts/users/bob/keys", `{"keys":""}`},
		{"POST", "/certs", `{"user":"bob","days":30,"passphrase":"a long passphrase"}`},
	} {
		p := newHeldPanel(t)
		if _, err := p.policy.Save(access.Policy{Groups: []access.Group{
			{Name: "hosts", Permissions: map[access.Section]access.Level{access.Host: access.Manage}, Users: []string{"mallory"}},
			{Name: "system", Permissions: map[access.Section]access.Level{access.System: access.Manage}, SystemGroups: []string{"ops"}},
		}}); err != nil {
			t.Fatal(err)
		}
		p.users.set(auth.Account{Name: "mallory", Groups: []string{"sudo"}, Super: true})
		finish := p.hold(p.signIn("mallory"), change.method, "/api/v1/admin"+change.path, change.body)
		p.users.set(auth.Account{Name: "mallory"})
		p.gate.Refresh(context.Background())
		code, body := finish()
		if code != 403 || !strings.Contains(body, "superOnly") || len(p.asked) != 0 {
			t.Errorf("%s: %d %s, %d reached the helper", change.path, code, body, len(p.asked))
		}
	}
}

// Two administrators have the page open: the second must not bring back someone the first removed.
func TestGroupsAreNotSavedOverAnothersChange(t *testing.T) {
	p := newHeldPanel(t)
	p.users.set(auth.Account{Name: "anna", Super: true})
	c := p.signIn("anna")
	group := func(name string, users ...string) string {
		list, _ := json.Marshal(users)
		return fmt.Sprintf(`"groups":[{"name":%q,"users":%s,"systemGroups":[],"permissions":{"vms":"view"}}]`, name, list)
	}
	revision := func() string {
		var view struct{ Revision string }
		_, body := p.do(c, "GET", "/api/v1/access", "")
		if json.Unmarshal([]byte(body), &view); view.Revision == "" {
			t.Fatal(body)
		}
		return `{"revision":"` + view.Revision + `",`
	}
	if code, body := p.do(c, "PUT", "/api/v1/access", revision()+group("ops", "bob", "carol")+"}"); code != 200 {
		t.Fatal(code, body)
	}
	seen := revision()
	if code, body := p.do(c, "PUT", "/api/v1/access", seen+group("ops", "carol")+"}"); code != 200 {
		t.Fatal(code, body)
	}
	if code, body := p.do(c, "PUT", "/api/v1/access", seen+group("operators", "bob", "carol")+"}"); code != 409 || !strings.Contains(body, "changed") {
		t.Fatal(code, body)
	}
	if p.policy.Get().MaySignIn(auth.Account{Name: "bob"}) {
		t.Fatal("bob is back")
	}
	// Scripts that name no revision go on as before.
	if code, body := p.do(c, "PUT", "/api/v1/access", "{"+group("ops", "dave")+"}"); code != 200 {
		t.Fatal(code, body)
	}
}

// What the panel uses is what it stored, also when two save at once.
func TestMailSettingsSavedTogetherAgree(t *testing.T) {
	store, err := alert.OpenEmailStore("")
	if err != nil {
		t.Fatal(err)
	}
	m := alert.NewManager(t.TempDir(), "host", nil, func(time.Time) alert.Inputs { return alert.Inputs{} })
	mux := http.NewServeMux()
	RegisterEmail(mux, m, store, journal.Open(""))
	save := func(host string) {
		r := httptest.NewRequest("PUT", "/api/v1/alerts/email", strings.NewReader(`{"enabled":true,"host":"`+host+`","port":25,"security":"none","from":"a@example.com","to":["b@example.com"]}`))
		w := httptest.NewRecorder()
		if mux.ServeHTTP(w, r); w.Code != 200 {
			t.Error(w.Code, w.Body)
		}
	}
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.DiscardHandler))
	for range 3000 {
		var all sync.WaitGroup
		for _, host := range []string{"one.example.com", "two.example.com", "three.example.com", "four.example.com"} {
			all.Go(func() { save(host) })
		}
		all.Wait()
		used := reflect.ValueOf(m).Elem().FieldByName("email").FieldByName("Host").String()
		if used != store.Get().Host {
			t.Fatalf("mail goes to %s, stored is %s", used, store.Get().Host)
		}
	}
}

// Guesses from many addresses must not push everything else out of the history.
func TestFailedLoginsDoNotFillTheHistory(t *testing.T) {
	f, now := newFailedLogins(), time.Now()
	noted := map[string]int{}
	for n := range 5000 {
		noted[f.result("wrongPassword", now.Add(time.Duration(n)*100*time.Millisecond))]++
	}
	// 500 seconds: the first 20, one a minute after that, and each time the rest begins once.
	if noted["wrongPassword"] < 20 || noted["wrongPassword"] > 30 || noted["flood"] < 1 || noted["flood"] > 10 {
		t.Fatal(noted)
	}
	if got := f.result("locked", now.Add(24*time.Hour)); got != "locked" {
		t.Fatal(got)
	}
}
