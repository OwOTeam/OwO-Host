package alert

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"mime"
	"net"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mailer(t *testing.T, s EmailSettings, pool bool) EmailSender {
	t.Helper()
	return EmailSender{S: s, Now: func() time.Time { return time.Date(2026, 12, 11, 22, 0, 0, 0, time.UTC) }}
}

func parse(t *testing.T, raw string) (*mail.Message, string) {
	t.Helper()
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := msg.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.ReplaceAll(b.String(), "\r\n", ""), "\n", ""))
	if err != nil {
		t.Fatalf("body is not base64: %v", err)
	}
	return msg, string(decoded)
}

func TestMailThroughSTARTTLSWithPlainAuth(t *testing.T) {
	cfg, pool := testCerts(t)
	srv := newSMTP(t, func(s *smtpServer) { s.TLS, s.AuthOnlyAfterTLS = cfg, true })
	sender := mailer(t, settingsFor(srv, "starttls"), true)
	sender.TLS = &tls.Config{RootCAs: pool}
	err := sender.Send(context.Background(), "debian", Event{
		Alert: Alert{Key: "vm:1", Severity: Critical, Title: "虚拟机 prod 意外停止", Detail: "当前状态：已关机。"},
		Kind:  "firing", At: time.Date(2026, 12, 11, 22, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := srv.Sent()
	if len(got) != 1 || got[0].From != "owohost@example.com" || strings.Join(got[0].To, ",") != "admin@example.com,ops@example.com" || !srv.Authed {
		t.Fatalf("%+v authed=%v", got, srv.Authed)
	}
	msg, body := parse(t, got[0].Data)
	subject, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if subject != "[OwO! Host 严重] 虚拟机 prod 意外停止" {
		t.Fatalf("subject %q", subject)
	}
	for header, want := range map[string]string{"Mime-Version": "1.0", "Content-Type": "text/plain; charset=utf-8", "Content-Transfer-Encoding": "base64", "Auto-Submitted": "auto-generated"} {
		if msg.Header.Get(header) != want {
			t.Errorf("%s = %q", header, msg.Header.Get(header))
		}
	}
	if from, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("From")); from != "OwO! Host <owohost@example.com>" {
		t.Errorf("from %q", from)
	}
	if to := msg.Header.Get("To"); to != "admin@example.com, ops@example.com" {
		t.Errorf("to %q", to)
	}
	if date, err := msg.Header.Date(); err != nil || !date.Equal(time.Date(2026, 12, 11, 22, 0, 0, 0, time.UTC)) {
		t.Errorf("date %v %v", date, err)
	}
	if id := msg.Header.Get("Message-Id"); !strings.HasSuffix(id, "@example.com>") || !strings.HasPrefix(id, "<") {
		t.Errorf("message id %q", id)
	}
	for _, want := range []string{"OwO! Host 告警 · debian", "[严重] 虚拟机 prod 意外停止", "当前状态：已关机。"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q:\n%s", want, body)
		}
	}
}

func TestResolvedMailAndTLSFromTheStart(t *testing.T) {
	cfg, pool := testCerts(t)
	srv := newSMTP(t, func(s *smtpServer) { s.TLS, s.Implicit = cfg, true })
	sender := mailer(t, settingsFor(srv, "tls"), true)
	sender.TLS = &tls.Config{RootCAs: pool}
	ev := Event{Alert: Alert{Key: "vm:1", Severity: Critical, Title: "虚拟机 prod 意外停止", Detail: "已恢复运行"}, Kind: "resolved", At: time.Now()}
	if err := sender.Send(context.Background(), "debian", ev); err != nil {
		t.Fatal(err)
	}
	msg, body := parse(t, srv.Sent()[0].Data)
	if subject, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject")); subject != "[OwO! Host 恢复] 虚拟机 prod 意外停止" {
		t.Fatalf("%q", subject)
	}
	if !strings.Contains(body, "OwO! Host 恢复") {
		t.Fatal(body)
	}
}

func TestLoginOnlyServersAndNoAuthServers(t *testing.T) {
	cfg, pool := testCerts(t)
	srv := newSMTP(t, func(s *smtpServer) { s.TLS, s.AuthMechs = cfg, "LOGIN" })
	sender := mailer(t, settingsFor(srv, "starttls"), true)
	sender.TLS = &tls.Config{RootCAs: pool}
	if err := sender.SendMessage(context.Background(), "s", "b"); err != nil || !srv.Authed {
		t.Fatalf("LOGIN: %v authed=%v", err, srv.Authed)
	}
	// A local relay that needs no login and no encryption.
	relay := newSMTP(t, func(s *smtpServer) { s.AuthMechs = "" })
	plain := settingsFor(relay, "none")
	plain.Username, plain.Password = "", ""
	if err := mailer(t, plain, false).SendMessage(context.Background(), "s", "b"); err != nil || len(relay.Sent()) != 1 {
		t.Fatalf("relay: %v", err)
	}
	// Login given but the server asks for none: say so instead of sending without it.
	withUser := settingsFor(relay, "none")
	if err := mailer(t, withUser, false).SendMessage(context.Background(), "s", "b"); err == nil || !strings.Contains(err.Error(), "不要求登录") {
		t.Fatalf("%v", err)
	}
}

func TestFailuresAreExplainedAndNeverLeakThePassword(t *testing.T) {
	cfg, pool := testCerts(t)
	type scenario struct {
		name      string
		configure func(*smtpServer)
		security  string
		tweak     func(*EmailSettings, *EmailSender)
		want      []string
	}
	for _, c := range []scenario{
		{"wrong password", func(s *smtpServer) { s.TLS = cfg }, "starttls",
			func(e *EmailSettings, _ *EmailSender) { e.Password = "wrong-password" }, []string{"登录失败", "授权码", "535"}},
		{"no STARTTLS offered", func(s *smtpServer) { s.TLS, s.NoSTARTTLS = cfg, true }, "starttls", nil, []string{"不支持 STARTTLS", "明文"}},
		{"certificate not trusted", func(s *smtpServer) { s.TLS = cfg }, "starttls",
			func(_ *EmailSettings, snd *EmailSender) { snd.TLS = nil }, []string{"证书"}},
		{"plain port used as TLS", nil, "tls", nil, []string{"不是 SSL/TLS 端口"}},
		{"recipient refused", func(s *smtpServer) { s.TLS, s.RejectRcpt = cfg, map[string]string{"ops@example.com": "no such user"} }, "starttls", nil,
			[]string{"ops@example.com", "拒绝了这封邮件", "550"}},
		{"closed at once", func(s *smtpServer) { s.CloseAtGreeting = true }, "none",
			func(e *EmailSettings, _ *EmailSender) { e.Username, e.Password = "", "" }, []string{"中途断开"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := newSMTP(t, c.configure)
			set := settingsFor(srv, c.security)
			sender := mailer(t, set, true)
			sender.TLS = &tls.Config{RootCAs: pool}
			if c.tweak != nil {
				c.tweak(&set, &sender)
				sender.S = set
			}
			err := sender.SendMessage(context.Background(), "s", "b")
			if err == nil {
				t.Fatal("must fail")
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%q lacks %q", err, want)
				}
			}
			for _, secret := range []string{"s3cret!", "wrong-password"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("the error contains the password: %v", err)
				}
			}
			if len(srv.Sent()) != 0 {
				t.Error("nothing may be delivered after a failure")
			}
		})
	}
}

func TestStartTLSIsNeverSkippedAndNoPasswordGoesInTheClear(t *testing.T) {
	srv := newSMTP(t, func(s *smtpServer) { s.NoSTARTTLS = false })
	set := settingsFor(srv, "starttls")
	err := mailer(t, set, false).SendMessage(context.Background(), "s", "b")
	if err == nil || srv.Saw("AUTH") || srv.Saw("MAIL") {
		t.Fatalf("a server without STARTTLS must not get credentials or mail: %v", err)
	}
}

func TestNetworkFailures(t *testing.T) {
	srv := newSMTP(t, nil)
	set := settingsFor(srv, "none")
	set.Username, set.Password = "", ""
	srv.ln.Close()
	if err := mailer(t, set, false).SendMessage(context.Background(), "s", "b"); err == nil || !strings.Contains(err.Error(), "拒绝了连接") {
		t.Fatalf("%v", err)
	}
	hung := newSMTP(t, func(s *smtpServer) { s.Hang = true })
	set = settingsFor(hung, "none")
	set.Username, set.Password = "", ""
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	began := time.Now()
	if err := mailer(t, set, false).SendMessage(ctx, "s", "b"); err == nil || !strings.Contains(err.Error(), "超时") || time.Since(began) > 3*time.Second {
		t.Fatalf("%v after %v", err, time.Since(began))
	}
	set.Host = "no-such-host.invalid"
	if err := mailer(t, set, false).SendMessage(context.Background(), "s", "b"); err == nil {
		t.Fatal("an unknown host must fail")
	}
}

func TestAServerThatNeverEndsItsLineIsLeft(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	sent := make(chan int, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(20 * time.Second))
		total, piece := 0, bytes.Repeat([]byte("x"), 64<<10)
		for total < 64<<20 {
			n, err := c.Write(piece)
			total += n
			if err != nil {
				break
			}
		}
		sent <- total
	}()
	set := EmailSettings{Enabled: true, Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Security: "none", From: "a@example.com", To: []string{"b@example.com"}}
	if err := mailer(t, set, false).SendMessage(context.Background(), "s", "b"); err == nil || !strings.Contains(err.Error(), "不像邮件服务器") {
		t.Fatalf("%v", err)
	}
	if total := <-sent; total >= 64<<20 {
		t.Fatalf("the panel took all %d bytes", total)
	}
}

func TestMessagesCannotCarryInjectedHeaders(t *testing.T) {
	relay := newSMTP(t, func(s *smtpServer) { s.AuthMechs = "" })
	set := settingsFor(relay, "none")
	set.Username, set.Password = "", ""
	subject := "innocent\r\nBcc: attacker@example.com\r\nX-Evil: 1"
	if err := mailer(t, set, false).SendMessage(context.Background(), subject, "line\r\n.\r\nQUIT\r\n.dotted"); err != nil {
		t.Fatal(err)
	}
	got := relay.Sent()
	if len(got) != 1 || len(got[0].To) != 2 {
		t.Fatalf("%+v", got)
	}
	msg, body := parse(t, got[0].Data)
	if msg.Header.Get("Bcc") != "" || msg.Header.Get("X-Evil") != "" {
		t.Fatalf("a header was injected: %v", msg.Header)
	}
	if !strings.Contains(body, "line\n.\nQUIT\n.dotted") {
		t.Fatalf("the body must arrive intact, dots and all: %q", body)
	}
	for _, bad := range []string{"a@example.com\r\nBcc: x@example.com", "a@example.com>\nRCPT TO:<x@example.com"} {
		s := settingsFor(relay, "none")
		s.Username, s.Password = "", ""
		s.To = []string{bad}
		if err := s.Validate(); err == nil {
			t.Errorf("recipient %q must be refused", bad)
		}
		s.To, s.From = []string{"ok@example.com"}, bad
		if err := s.Validate(); err == nil {
			t.Errorf("sender %q must be refused", bad)
		}
	}
}

func TestValidate(t *testing.T) {
	ok := EmailSettings{Enabled: true, Host: "smtp.example.com", Port: 587, Security: "starttls", Username: "me", Password: "p", From: "OwO <owohost@example.com>", To: []string{"A <a@example.com>", "a@EXAMPLE.com", "b@example.com"}}
	good := ok
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	if good.From != "owohost@example.com" || strings.Join(good.To, ",") != "a@example.com,b@example.com" {
		t.Fatalf("addresses are normalised and duplicates dropped: %+v", good)
	}
	for name, mutate := range map[string]func(*EmailSettings){
		"no host":               func(s *EmailSettings) { s.Host = "" },
		"host with a path":      func(s *EmailSettings) { s.Host = "smtp.example.com/x" },
		"host with spaces":      func(s *EmailSettings) { s.Host = "smtp example.com" },
		"port zero":             func(s *EmailSettings) { s.Port = 0 },
		"port too big":          func(s *EmailSettings) { s.Port = 70000 },
		"unknown security":      func(s *EmailSettings) { s.Security = "ssl3" },
		"password without user": func(s *EmailSettings) { s.Username = "" },
		"login in the clear":    func(s *EmailSettings) { s.Security = "none" },
		"bad sender":            func(s *EmailSettings) { s.From = "not an address" },
		"no recipients":         func(s *EmailSettings) { s.To = nil },
		"bad recipient":         func(s *EmailSettings) { s.To = []string{"nope"} },
		"too many recipients":   func(s *EmailSettings) { s.To = manyAddresses(11) },
		"newline in the user":   func(s *EmailSettings) { s.Username = "me\nRCPT" },
		"nul in the password":   func(s *EmailSettings) { s.Password = "a\x00b" },
	} {
		s := ok
		s.To = append([]string(nil), ok.To...)
		mutate(&s)
		if s.Validate() == nil {
			t.Errorf("%s must be refused", name)
		}
	}
	local := ok
	local.Host, local.Security = "127.0.0.1", "none"
	if err := local.Validate(); err != nil {
		t.Errorf("a login to a local relay without encryption is allowed: %v", err)
	}
	if (EmailSettings{Enabled: false}).Configured() || !good.Configured() {
		t.Error("Configured follows Enabled and validity")
	}
}

func manyAddresses(n int) []string {
	var out []string
	for i := 0; i < n; i++ {
		out = append(out, "user"+string(rune('a'+i))+"@example.com")
	}
	return out
}

func TestEmailStoreKeepsThePasswordOutOfTheViewAndOnDiskProtected(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenEmailStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got.Port != 587 || got.Security != "starttls" || got.Enabled {
		t.Fatalf("defaults: %+v", got)
	}
	set := EmailSettings{Enabled: true, Host: "smtp.example.com", Port: 465, Security: "tls", Username: "me", Password: "first-secret", From: "a@example.com", To: []string{"b@example.com"}}
	if _, err := store.Save(set, SetPassword); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "email.json"))
	if strings.Contains(string(raw), `"password"`) {
		t.Fatalf("the password is not a plain field:\n%s", raw)
	}
	if info, _ := os.Stat(filepath.Join(dir, "email.json")); os.PathSeparator == '/' && info.Mode().Perm() != 0o600 {
		t.Fatalf("the file holds a secret: %v", info.Mode())
	}
	again, err := OpenEmailStore(dir)
	if err != nil || again.Get().Password != "first-secret" || again.Get().Host != "smtp.example.com" {
		t.Fatalf("%+v %v", again.Get(), err)
	}
	// Changing other fields keeps the password; clearing removes it.
	set.From, set.Host, set.Password = "c@example.com", " SMTP.example.com", "ignored"
	if got, err := again.Save(set, KeepPassword); err != nil || got.Password != "first-secret" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := again.Save(set, SetPassword); err != nil || again.Get().Password != "ignored" {
		t.Fatalf("%v", err)
	}
	set.Username = ""
	if got, err := again.Save(set, ClearPassword); err != nil || got.Password != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if reopened, _ := OpenEmailStore(dir); reopened.Get().Password != "" {
		t.Fatal("clearing must be saved")
	}
	// An invalid change is refused and nothing is written.
	bad := set
	bad.Port = 0
	if _, err := again.Save(bad, KeepPassword); err == nil || again.Get().Port != 465 {
		t.Fatalf("%v", err)
	}
	os.WriteFile(filepath.Join(dir, "email.json"), []byte("{broken"), 0o600)
	if _, err := OpenEmailStore(dir); err == nil {
		t.Fatal("a damaged file must be reported, not replaced with defaults")
	}
}

// The stored password belongs to the server and account it was typed for.
func TestStoredPasswordStaysWithItsServerAndAccount(t *testing.T) {
	store, err := OpenEmailStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	set := EmailSettings{Enabled: true, Host: "smtp.example.com", Port: 465, Security: "tls", Username: "me", Password: "first-secret", From: "a@example.com", To: []string{"b@example.com"}}
	if _, err := store.Save(set, SetPassword); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*EmailSettings){
		"host":       func(s *EmailSettings) { s.Host = "smtp.example.net" },
		"port":       func(s *EmailSettings) { s.Port = 587 },
		"encryption": func(s *EmailSettings) { s.Security = "starttls" },
		"username":   func(s *EmailSettings) { s.Username = "other" },
	} {
		next := set
		next.Password = ""
		change(&next)
		if got, err := store.Resolve(next, KeepPassword); err != ErrPasswordNeeded || got.Password != "" {
			t.Errorf("%s: %+v %v", name, got, err)
		}
		if _, err := store.Save(next, KeepPassword); err != ErrPasswordNeeded || store.Get().Host != set.Host || store.Get().Port != set.Port {
			t.Errorf("%s: a refused change must leave the settings: %v", name, err)
		}
		next.Password = "typed again"
		if got, err := store.Resolve(next, SetPassword); err != nil || got.Password != "typed again" {
			t.Errorf("%s with a new password: %+v %v", name, got, err)
		}
	}
}

func TestManagerSendsAlertMailAndTestsUnsavedSettings(t *testing.T) {
	relay := newSMTP(t, func(s *smtpServer) { s.AuthMechs = "" })
	m, in := newManager(t, "")
	set := settingsFor(relay, "none")
	set.Username, set.Password = "", ""
	m.SetEmail(set)

	in.Machines = []Machine{{ID: "1", Name: "prod", Power: "poweredOn", Protected: true}}
	tick(m)
	in.Machines = []Machine{{ID: "1", Name: "prod", Power: "poweredOff", Protected: true}}
	tick(m)
	if got := relay.Sent(); len(got) != 1 {
		t.Fatalf("%d messages", len(got))
	}
	v := m.View()
	if len(v.Channels) != 1 || v.Channels[0].Label != "邮件 · 127.0.0.1" || !v.Channels[0].OK || v.History[0].Delivered != 1 {
		t.Fatalf("%+v", v)
	}
	if res := m.Test(context.Background()); len(res) != 1 || !res[0].OK || len(relay.Sent()) != 2 {
		t.Fatalf("%+v", res)
	}

	// The form can be tried before it is saved, and not hammered.
	other := newSMTP(t, func(s *smtpServer) { s.AuthMechs = "" })
	trial := settingsFor(other, "none")
	trial.Username, trial.Password = "", ""
	in.Now = in.Now.Add(10 * time.Second)
	if err := m.TestEmail(context.Background(), trial); err != nil || len(other.Sent()) != 1 {
		t.Fatalf("%v", err)
	}
	if err := m.TestEmail(context.Background(), trial); err != ErrTooSoon || len(other.Sent()) != 1 {
		t.Fatalf("a second test right away must wait: %v", err)
	}
	in.Now = in.Now.Add(10 * time.Second)
	trial.Port = 1
	if err := m.TestEmail(context.Background(), trial); err == nil || !strings.Contains(err.Error(), "拒绝了连接") {
		t.Fatalf("%v", err)
	}
	trial.Port = 0
	in.Now = in.Now.Add(10 * time.Second)
	if err := m.TestEmail(context.Background(), trial); err == nil || !strings.Contains(err.Error(), "端口") {
		t.Fatalf("an invalid form is explained: %v", err)
	}
	// Turned off, mail stops and the channel disappears.
	set.Enabled = false
	m.SetEmail(set)
	if len(m.View().Channels) != 0 {
		t.Fatal("a disabled mail channel is not listed")
	}
}

func TestWebhooksAndMailKeepSeparateStatus(t *testing.T) {
	hook := newReceiver(200)
	defer hook.srv.Close()
	relay := newSMTP(t, func(s *smtpServer) { s.AuthMechs = "" })
	m, in := newManager(t, "", hook.srv.URL)
	set := settingsFor(relay, "none")
	set.Username, set.Password = "", ""
	m.SetEmail(set)
	in.Machines = []Machine{{ID: "1", Name: "a", Power: "poweredOn"}}
	tick(m)
	in.Machines = []Machine{{ID: "1", Name: "a", Power: "poweredOff"}}
	tick(m)
	v := m.View()
	if len(v.Channels) != 2 || !v.Channels[0].OK || !v.Channels[1].OK || v.History[0].Delivered != 2 {
		t.Fatalf("%+v", v)
	}
	hook.mu.Lock()
	hook.status = 500
	hook.mu.Unlock()
	in.Machines = []Machine{{ID: "1", Name: "a", Power: "poweredOn"}}
	tick(m)
	v = m.View()
	if v.Channels[0].OK || !v.Channels[1].OK || v.History[0].Delivered != 1 || v.History[0].Failed != 1 {
		t.Fatalf("one channel failing must not hide the other: %+v", v)
	}
}
