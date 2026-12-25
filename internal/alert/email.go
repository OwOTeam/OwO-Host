package alert

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"owohost/internal/i18n"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"owohost/internal/secret"
)

// EmailSettings is everything needed to send alert mail through an SMTP server.
type EmailSettings struct {
	Enabled  bool     `json:"enabled"`
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Security string   `json:"security"` // "starttls", "tls" (the connection starts encrypted) or "none"
	Username string   `json:"username"`
	Password string   `json:"-"`
	From     string   `json:"from"`
	To       []string `json:"to"`
}

const (
	maxRecipients = 10
	dialTimeout   = 10 * time.Second
	sendTimeout   = 40 * time.Second
)

// Configured reports whether there is enough to send with.
func (s EmailSettings) Configured() bool { return s.Enabled && s.Validate() == nil }

// Label is what the page shows for this channel: the server, never the account.
func (s EmailSettings) Label() string { return i18n.T("Email · %s", s.Host) }

func clean(field string) bool { return !strings.ContainsAny(field, "\r\n\x00") }

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// Validate checks the settings and normalises the addresses.
func (s *EmailSettings) Validate() error {
	s.Host = strings.TrimSpace(s.Host)
	switch {
	case s.Host == "" || len(s.Host) > 253 || strings.ContainsAny(s.Host, " /\\@?#\"'<>") || !clean(s.Host):
		return i18n.Errorf("the server address is wrong; give a host name or IP, such as smtp.example.com")
	case s.Port < 1 || s.Port > 65535:
		return i18n.Errorf("the port must be between 1 and 65535")
	case s.Security != "starttls" && s.Security != "tls" && s.Security != "none":
		return i18n.Errorf("encryption must be STARTTLS, SSL/TLS or none")
	case !clean(s.Username) || len(s.Username) > 256:
		return i18n.Errorf("the username is not valid")
	case !clean(s.Password) || len(s.Password) > 512:
		return i18n.Errorf("the password is not valid")
	case s.Username == "" && s.Password != "":
		return i18n.Errorf("a password needs a username")
	case s.Username != "" && s.Security == "none" && !isLoopback(s.Host):
		return i18n.Errorf("an unencrypted connection cannot send a username and password; use STARTTLS or SSL/TLS")
	}
	from, err := mail.ParseAddress(strings.TrimSpace(s.From))
	if err != nil || !clean(s.From) {
		return i18n.Errorf("the sender is not a valid email address")
	}
	s.From = from.Address
	if len(s.To) == 0 {
		return i18n.Errorf("give at least one recipient")
	}
	if len(s.To) > maxRecipients {
		return i18n.Errorf("at most %d recipients", maxRecipients)
	}
	seen := map[string]bool{}
	to := make([]string, 0, len(s.To))
	for _, raw := range s.To {
		addr, err := mail.ParseAddress(strings.TrimSpace(raw))
		if err != nil || !clean(raw) {
			return i18n.Errorf("recipient %q is not a valid email address", truncate(raw, 60))
		}
		if key := strings.ToLower(addr.Address); !seen[key] {
			seen[key] = true
			to = append(to, addr.Address)
		}
	}
	s.To = to
	return nil
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// EmailSender sends mail for one set of settings. TLS and Dial exist for tests.
type EmailSender struct {
	S    EmailSettings
	TLS  *tls.Config
	Dial func(ctx context.Context, address string) (net.Conn, error)
	Now  func() time.Time
}

func (e EmailSender) ID() string    { return "email" }
func (e EmailSender) Label() string { return e.S.Label() }

// Send mails an alert event.
func (e EmailSender) Send(ctx context.Context, host string, ev Event) error {
	tag := i18n.T("Alert")
	switch ev.Kind {
	case "resolved":
		tag = i18n.T("Resolved")
	case Notice:
		tag = i18n.T("Notice")
	}
	subject := fmt.Sprintf("[OwO! Host %s] %s", tag, ev.Title)
	if ev.Severity == Critical && ev.Kind != "resolved" {
		subject = i18n.T("[OwO! Host Critical] %s", ev.Title)
	}
	return e.SendMessage(ctx, subject, text(host, ev))
}

// SendMessage mails one plain text message to every recipient.
func (e EmailSender) SendMessage(ctx context.Context, subject, body string) (err error) {
	s := e.S
	if err := s.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	address := net.JoinHostPort(strings.Trim(s.Host, "[]"), strconv.Itoa(s.Port))
	conn, err := e.dial(ctx, address)
	if err != nil {
		return friendly(err, s)
	}
	defer conn.Close()
	conn = &bounded{Conn: conn, left: maxAnswers}
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	cfg := e.tlsConfig(s.Host)
	if s.Security == "tls" {
		tc := tls.Client(conn, cfg)
		if err := tc.HandshakeContext(ctx); err != nil {
			return friendly(err, s)
		}
		conn = tc
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return friendly(err, s)
	}
	defer c.Close()
	if err := c.Hello(localName()); err != nil {
		return friendly(err, s)
	}
	if s.Security == "starttls" {
		// Never fall back to plain text: a server that cannot encrypt is not used.
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return i18n.Errorf("the server does not support STARTTLS; nothing was sent so that the password and alerts do not travel in clear text. Use SSL/TLS instead (usually port 465)")
		}
		if err := c.StartTLS(cfg); err != nil {
			return friendly(err, s)
		}
	}
	if s.Username != "" {
		auth, err := chooseAuth(c, s)
		if err != nil {
			return err
		}
		if err := c.Auth(auth); err != nil {
			return friendly(err, s)
		}
	}
	if err := c.Mail(s.From); err != nil {
		return friendly(err, s)
	}
	for _, to := range s.To {
		if err := c.Rcpt(to); err != nil {
			return i18n.Errorf("recipient %s: %w", to, friendly(err, s))
		}
	}
	w, err := c.Data()
	if err != nil {
		return friendly(err, s)
	}
	if _, err := io.WriteString(w, buildMessage(s.From, s.To, subject, body, e.now(), s.Host)); err != nil {
		return friendly(err, s)
	}
	if err := w.Close(); err != nil {
		return friendly(err, s)
	}
	c.Quit()
	return nil
}

// maxAnswers is far more than a mail server says for one message.
const maxAnswers = 1 << 20

var errTooMuch = errors.New("the mail server sends too much")

// bounded ends a connection that brings more than left. The SMTP client reads whole lines, however
// long, into memory.
type bounded struct {
	net.Conn
	left int
}

func (b *bounded) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, errTooMuch
	}
	n, err := b.Conn.Read(p[:min(len(p), b.left)])
	b.left -= n
	return n, err
}

func (e EmailSender) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e EmailSender) dial(ctx context.Context, address string) (net.Conn, error) {
	if e.Dial != nil {
		return e.Dial(ctx, address)
	}
	d := net.Dialer{Timeout: dialTimeout}
	return d.DialContext(ctx, "tcp", address)
}

func (e EmailSender) tlsConfig(host string) *tls.Config {
	if e.TLS != nil {
		cfg := e.TLS.Clone()
		cfg.ServerName = strings.Trim(host, "[]")
		return cfg
	}
	return &tls.Config{ServerName: strings.Trim(host, "[]"), MinVersion: tls.VersionTLS12}
}

func localName() string {
	if h, err := os.Hostname(); err == nil && h != "" && !strings.ContainsAny(h, " \r\n") {
		return h
	}
	return "localhost"
}

// chooseAuth picks PLAIN, then LOGIN, then CRAM-MD5, whichever the server offers.
func chooseAuth(c *smtp.Client, s EmailSettings) (smtp.Auth, error) {
	ok, offered := c.Extension("AUTH")
	if !ok {
		return nil, i18n.Errorf("the server does not ask for sign-in but a username is set; clear the username and password, or check the server address and port")
	}
	offered = strings.ToUpper(offered)
	switch {
	case strings.Contains(offered, "PLAIN"):
		return smtp.PlainAuth("", s.Username, s.Password, s.Host), nil
	case strings.Contains(offered, "LOGIN"):
		return loginAuth{s.Username, s.Password}, nil
	case strings.Contains(offered, "CRAM-MD5"):
		return smtp.CRAMMD5Auth(s.Username, s.Password), nil
	}
	return nil, i18n.Errorf("the server only offers these sign-in methods, which the panel does not support: %s", truncate(offered, 60))
}

// loginAuth is the LOGIN mechanism, which some mail systems offer instead of PLAIN.
type loginAuth struct{ user, pass string }

func (a loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS && !isLoopback(server.Name) {
		return "", nil, i18n.Errorf("an unencrypted connection cannot send a password")
	}
	return "LOGIN", nil, nil
}

func (a loginAuth) Next(from []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(string(from))) {
	case "username:":
		return []byte(a.user), nil
	case "password:":
		return []byte(a.pass), nil
	}
	return nil, i18n.Errorf("the server's sign-in prompt is not recognized")
}

// buildMessage makes the message text: UTF-8 everywhere, the body in base64, and no way for
// a title or an address to add headers of its own.
func buildMessage(from string, to []string, subject, body string, now time.Time, host string) string {
	oneLine := func(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }
	id := make([]byte, 12)
	rand.Read(id)
	domain := "owohost.local"
	if _, d, ok := strings.Cut(from, "@"); ok && clean(d) {
		domain = d
	}
	var b strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&b, format+"\r\n", a...) }
	line("From: %s <%s>", mime.BEncoding.Encode("utf-8", "OwO! Host"), from)
	line("To: %s", strings.Join(to, ", "))
	line("Subject: %s", mime.BEncoding.Encode("utf-8", oneLine(subject)))
	line("Date: %s", now.Format(time.RFC1123Z))
	line("Message-ID: <%s@%s>", hex.EncodeToString(id), domain)
	line("MIME-Version: 1.0")
	line("Content-Type: text/plain; charset=utf-8")
	line("Content-Transfer-Encoding: base64")
	line("Auto-Submitted: auto-generated")
	line("X-Mailer: OwO! Host")
	line("")
	encoded := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(body, "\r\n", "\n")))
	for len(encoded) > 76 {
		line("%s", encoded[:76])
		encoded = encoded[76:]
	}
	line("%s", encoded)
	return b.String()
}

// friendly turns a network or protocol error into something an administrator can act on,
// keeping the server's own words, which usually say exactly what is wrong.
func friendly(err error, s EmailSettings) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	var tp *textproto.Error
	switch {
	case errors.As(err, &tp):
		reason := i18n.T("the server replied %d: %s", tp.Code, truncate(strings.TrimSpace(tp.Msg), 160))
		switch {
		case tp.Code == 535 || tp.Code == 534 || tp.Code == 530 || tp.Code == 454:
			return i18n.Errorf("sign-in failed. Check the username and password; QQ, 163, Gmail and others usually need an app password or authorization code, not the sign-in password (%s)", reason)
		case tp.Code == 550 || tp.Code == 551 || tp.Code == 553 || tp.Code == 554 || tp.Code == 552:
			return i18n.Errorf("the server rejected this message; usually the sender differs from the sign-in account, or a recipient is not accepted (%s)", reason)
		}
		return errors.New(reason)
	case errors.Is(err, errTooMuch):
		return i18n.Errorf("%s:%d does not answer like a mail server; check the address and port", s.Host, s.Port)
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "i/o timeout"):
		return i18n.Errorf("connecting to %s:%d timed out; check the address, port and network", s.Host, s.Port)
	case strings.Contains(msg, "connection refused") || strings.Contains(msg, "actively refused"):
		return i18n.Errorf("%s:%d refused the connection; wrong port or the service is off", s.Host, s.Port)
	case strings.Contains(msg, "no such host") || strings.Contains(msg, "server misbehaving"):
		return i18n.Errorf("host %s was not found; check the spelling and DNS", s.Host)
	case strings.Contains(msg, "first record does not look like a TLS handshake"):
		return i18n.Errorf("that is not an SSL/TLS port. Choose STARTTLS (587) or no encryption (25); SSL/TLS usually uses 465")
	case strings.Contains(msg, "x509:") || strings.Contains(msg, "tls:"):
		return i18n.Errorf("the encrypted connection failed: %s. The server certificate is not trusted, or its domain does not match \"%s\"", truncate(strings.TrimPrefix(msg, "tls: "), 140), s.Host)
	case errors.Is(err, io.EOF) || strings.Contains(msg, "unexpected EOF") || strings.Contains(msg, "connection reset"):
		return i18n.Errorf("the server closed the connection midway, often because port and encryption do not match (465 takes SSL/TLS, 587 takes STARTTLS)")
	}
	return errors.New(truncate(msg, 200))
}

// EmailStore keeps the settings on disk and hands them out.
type EmailStore struct {
	path string
	mu   sync.Mutex
	cur  EmailSettings
}

type emailFile struct {
	EmailSettings
	Secret *struct {
		Kind string `json:"kind"`
		Data string `json:"data"`
	} `json:"secret,omitempty"`
}

// OpenEmailStore loads email.json from dir. An empty dir keeps the settings in memory.
func OpenEmailStore(dir string) (*EmailStore, error) {
	s := &EmailStore{cur: EmailSettings{Port: 587, Security: "starttls"}}
	if dir == "" {
		return s, nil
	}
	s.path = filepath.Join(dir, "email.json")
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var f emailFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("email.json is damaged: %w", err)
	}
	s.cur = f.EmailSettings
	if f.Secret != nil {
		blob, err := base64.StdEncoding.DecodeString(f.Secret.Data)
		if err == nil {
			if plain, err := secret.Unprotect(blob, f.Secret.Kind); err == nil {
				s.cur.Password = string(plain)
			}
		}
	}
	return s, nil
}

func (s *EmailStore) Get() EmailSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.cur
	c.To = append([]string(nil), c.To...)
	return c
}

// PasswordChange says what to do with the stored password.
type PasswordChange int

const (
	KeepPassword PasswordChange = iota
	SetPassword
	ClearPassword
)

// ErrPasswordNeeded is returned when the stored password would go to another server or account
// than the one it was typed for.
var ErrPasswordNeeded = i18n.Errorf("the server, port, encryption or username changed; type the password again")

// sameLogin says whether both settings sign in to the same server in the same way.
func (s EmailSettings) sameLogin(o EmailSettings) bool {
	return strings.EqualFold(strings.TrimSpace(s.Host), strings.TrimSpace(o.Host)) &&
		s.Port == o.Port && s.Security == o.Security && s.Username == o.Username
}

// Resolve fills in the password next is to be used with. With KeepPassword that is the stored one,
// and the Password field of next is ignored.
func (s *EmailStore) Resolve(next EmailSettings, change PasswordChange) (EmailSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.resolve(next, change)
}

func (s *EmailStore) resolve(next EmailSettings, change PasswordChange) (EmailSettings, error) {
	switch change {
	case KeepPassword:
		// Without a username nothing signs in, and Validate asks to clear the password instead.
		if s.cur.Password != "" && next.Username != "" && !next.sameLogin(s.cur) {
			return EmailSettings{}, ErrPasswordNeeded
		}
		next.Password = s.cur.Password
	case ClearPassword:
		next.Password = ""
	}
	return next, nil
}

// Save validates and stores the settings, with the password Resolve gives.
func (s *EmailStore) Save(next EmailSettings, change PasswordChange) (EmailSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.resolve(next, change)
	if err != nil {
		return EmailSettings{}, err
	}
	if err := next.Validate(); err != nil {
		return EmailSettings{}, err
	}
	if s.path != "" {
		if err := s.write(next); err != nil {
			return EmailSettings{}, err
		}
	}
	s.cur = next
	return next, nil
}

func (s *EmailStore) write(c EmailSettings) error {
	f := emailFile{EmailSettings: c}
	if c.Password != "" {
		blob, kind, err := secret.Protect([]byte(c.Password))
		if err != nil {
			return i18n.Errorf("cannot protect the password: %w", err)
		}
		f.Secret = &struct {
			Kind string `json:"kind"`
			Data string `json:"data"`
		}{kind, base64.StdEncoding.EncodeToString(blob)}
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
