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
func (s EmailSettings) Label() string { return "邮件 · " + s.Host }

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
		return errors.New("服务器地址不正确，填主机名或 IP，例如 smtp.example.com")
	case s.Port < 1 || s.Port > 65535:
		return errors.New("端口必须在 1 到 65535 之间")
	case s.Security != "starttls" && s.Security != "tls" && s.Security != "none":
		return errors.New("加密方式只能是 STARTTLS、SSL/TLS 或不加密")
	case !clean(s.Username) || len(s.Username) > 256:
		return errors.New("用户名不正确")
	case !clean(s.Password) || len(s.Password) > 512:
		return errors.New("密码不正确")
	case s.Username == "" && s.Password != "":
		return errors.New("设置了密码就需要用户名")
	case s.Username != "" && s.Security == "none" && !isLoopback(s.Host):
		return errors.New("不加密的连接不能发送用户名和密码，请改用 STARTTLS 或 SSL/TLS")
	}
	from, err := mail.ParseAddress(strings.TrimSpace(s.From))
	if err != nil || !clean(s.From) {
		return errors.New("发件人不是有效的邮箱地址")
	}
	s.From = from.Address
	if len(s.To) == 0 {
		return errors.New("至少填写一个收件人")
	}
	if len(s.To) > maxRecipients {
		return fmt.Errorf("收件人最多 %d 个", maxRecipients)
	}
	seen := map[string]bool{}
	to := make([]string, 0, len(s.To))
	for _, raw := range s.To {
		addr, err := mail.ParseAddress(strings.TrimSpace(raw))
		if err != nil || !clean(raw) {
			return fmt.Errorf("收件人 %q 不是有效的邮箱地址", truncate(raw, 60))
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
	tag := "告警"
	switch ev.Kind {
	case "resolved":
		tag = "恢复"
	case Notice:
		tag = "通知"
	}
	subject := fmt.Sprintf("[OwO! Host %s] %s", tag, ev.Title)
	if ev.Severity == Critical && ev.Kind != "resolved" {
		subject = fmt.Sprintf("[OwO! Host 严重] %s", ev.Title)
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
			return errors.New("服务器不支持 STARTTLS：为了不让密码和告警明文传输，已拒绝发送。可改用 SSL/TLS（通常端口 465）")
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
			return fmt.Errorf("收件人 %s：%w", to, friendly(err, s))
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
		return nil, errors.New("服务器不要求登录，但这里填了用户名；请清空用户名和密码，或确认服务器地址和端口")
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
	return nil, fmt.Errorf("服务器只支持 %s 这些登录方式，面板支持不了", truncate(offered, 60))
}

// loginAuth is the LOGIN mechanism, which some mail systems offer instead of PLAIN.
type loginAuth struct{ user, pass string }

func (a loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS && !isLoopback(server.Name) {
		return "", nil, errors.New("不加密的连接不能发送密码")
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
	return nil, errors.New("服务器的登录提示无法识别")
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
		reason := fmt.Sprintf("服务器回复 %d：%s", tp.Code, truncate(strings.TrimSpace(tp.Msg), 160))
		switch {
		case tp.Code == 535 || tp.Code == 534 || tp.Code == 530 || tp.Code == 454:
			return fmt.Errorf("登录失败。检查用户名和密码；QQ、163、Gmail 等通常要用“授权码”或“应用专用密码”，不是登录密码（%s）", reason)
		case tp.Code == 550 || tp.Code == 551 || tp.Code == 553 || tp.Code == 554 || tp.Code == 552:
			return fmt.Errorf("服务器拒绝了这封邮件，常见原因是发件人与登录账号不一致，或收件人不被接受（%s）", reason)
		}
		return errors.New(reason)
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "i/o timeout"):
		return fmt.Errorf("连接 %s:%d 超时，检查地址、端口和网络", s.Host, s.Port)
	case strings.Contains(msg, "connection refused") || strings.Contains(msg, "actively refused"):
		return fmt.Errorf("%s:%d 拒绝了连接，端口不对或服务没有开", s.Host, s.Port)
	case strings.Contains(msg, "no such host") || strings.Contains(msg, "server misbehaving"):
		return fmt.Errorf("找不到主机 %s，检查拼写和 DNS", s.Host)
	case strings.Contains(msg, "first record does not look like a TLS handshake"):
		return errors.New("对方不是 SSL/TLS 端口。这个端口应该选 STARTTLS（587）或不加密（25），SSL/TLS 通常用 465")
	case strings.Contains(msg, "x509:") || strings.Contains(msg, "tls:"):
		return fmt.Errorf("加密连接失败：%s。服务器证书不被信任，或证书里的域名和“%s”对不上", truncate(strings.TrimPrefix(msg, "tls: "), 140), s.Host)
	case errors.Is(err, io.EOF) || strings.Contains(msg, "unexpected EOF") || strings.Contains(msg, "connection reset"):
		return errors.New("服务器中途断开了连接。常见于端口和加密方式不匹配（465 用 SSL/TLS，587 用 STARTTLS）")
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

// Save validates and stores the settings. With KeepPassword the stored password stays and the
// Password field of next is ignored.
func (s *EmailStore) Save(next EmailSettings, change PasswordChange) (EmailSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch change {
	case KeepPassword:
		next.Password = s.cur.Password
	case ClearPassword:
		next.Password = ""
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
			return fmt.Errorf("无法保护密码：%w", err)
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
