package alert

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// A small SMTP server for tests. It speaks enough of the protocol (EHLO, STARTTLS, AUTH PLAIN
// and LOGIN, MAIL, RCPT, DATA) and can be told to misbehave in the ways real servers do.
type received struct {
	From string
	To   []string
	Data string
}

type smtpServer struct {
	t  *testing.T
	ln net.Listener

	TLS              *tls.Config // when set, STARTTLS is offered (or the connection is TLS from the start)
	Implicit         bool
	NoSTARTTLS       bool   // offer no STARTTLS even though TLS is configured
	AuthMechs        string // "PLAIN LOGIN" etc.; empty offers no AUTH at all
	AuthOnlyAfterTLS bool
	User, Pass       string
	RejectRcpt       map[string]string
	CloseAtGreeting  bool
	Hang             bool

	mu       sync.Mutex
	Messages []received
	Commands []string
	Authed   bool
}

func newSMTP(t *testing.T, configure func(*smtpServer)) *smtpServer {
	t.Helper()
	s := &smtpServer{t: t, AuthMechs: "PLAIN LOGIN", User: "user", Pass: "s3cret!"}
	if configure != nil {
		configure(s)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if s.Implicit {
		ln = tls.NewListener(ln, s.TLS)
	}
	s.ln = ln
	t.Cleanup(func() { ln.Close() })
	go s.accept()
	return s
}

func (s *smtpServer) Port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *smtpServer) Sent() []received {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]received(nil), s.Messages...)
}

func (s *smtpServer) Saw(prefix string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.Commands {
		if strings.HasPrefix(strings.ToUpper(c), prefix) {
			return true
		}
	}
	return false
}

func (s *smtpServer) accept() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.serve(c)
	}
}

func (s *smtpServer) serve(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(20 * time.Second))
	if s.Hang {
		time.Sleep(5 * time.Second)
		return
	}
	if s.CloseAtGreeting {
		return
	}
	encrypted := s.Implicit
	reader := textproto.NewReader(bufio.NewReader(c))
	say := func(format string, a ...string) {
		line := format
		for _, x := range a {
			line = strings.Replace(line, "%s", x, 1)
		}
		c.Write([]byte(line + "\r\n"))
	}
	say("220 test.example ESMTP ready")
	var from string
	var rcpts []string
	for {
		line, err := reader.ReadLine()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.Commands = append(s.Commands, line)
		s.mu.Unlock()
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"):
			say("250-test.example")
			if s.TLS != nil && !encrypted && !s.NoSTARTTLS {
				say("250-STARTTLS")
			}
			if s.AuthMechs != "" && (encrypted || !s.AuthOnlyAfterTLS) {
				say("250-AUTH %s", s.AuthMechs)
			}
			say("250 8BITMIME")
		case upper == "STARTTLS":
			say("220 go ahead")
			tc := tls.Server(c, s.TLS)
			if err := tc.Handshake(); err != nil {
				return
			}
			c = tc
			reader = textproto.NewReader(bufio.NewReader(tc))
			encrypted = true
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			arg := strings.TrimSpace(line[len("AUTH PLAIN"):])
			if arg == "" {
				say("334 ")
				arg, _ = reader.ReadLine()
			}
			raw, _ := base64.StdEncoding.DecodeString(arg)
			parts := strings.Split(string(raw), "\x00")
			if len(parts) == 3 && parts[1] == s.User && parts[2] == s.Pass {
				s.mu.Lock()
				s.Authed = true
				s.mu.Unlock()
				say("235 2.7.0 Authentication successful")
			} else {
				say("535 5.7.8 Username and Password not accepted")
			}
		case upper == "AUTH LOGIN":
			say("334 VXNlcm5hbWU6")
			u, _ := reader.ReadLine()
			say("334 UGFzc3dvcmQ6")
			p, _ := reader.ReadLine()
			user, _ := base64.StdEncoding.DecodeString(u)
			pass, _ := base64.StdEncoding.DecodeString(p)
			if string(user) == s.User && string(pass) == s.Pass {
				s.mu.Lock()
				s.Authed = true
				s.mu.Unlock()
				say("235 2.7.0 Authentication successful")
			} else {
				say("535 5.7.8 Username and Password not accepted")
			}
		case strings.HasPrefix(upper, "MAIL FROM:"):
			from = angle(line)
			rcpts = nil
			say("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			to := angle(line)
			if why, bad := s.RejectRcpt[to]; bad {
				say("550 5.1.1 %s", why)
				continue
			}
			rcpts = append(rcpts, to)
			say("250 OK")
		case upper == "DATA":
			say("354 end with <CRLF>.<CRLF>")
			data, err := reader.ReadDotBytes()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.Messages = append(s.Messages, received{From: from, To: rcpts, Data: string(data)})
			s.mu.Unlock()
			say("250 2.0.0 queued")
		case upper == "QUIT":
			say("221 bye")
			return
		default:
			say("502 command not implemented")
		}
	}
}

// testCerts returns a server TLS config and a client pool that trusts it, for 127.0.0.1.
func testCerts(t *testing.T) (server *tls.Config, pool *x509.CertPool) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test-smtp"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, DNSNames: []string{"localhost"},
		IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool = x509.NewCertPool()
	pool.AddCert(cert)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, pool
}

func settingsFor(s *smtpServer, security string) EmailSettings {
	return EmailSettings{
		Enabled: true, Host: "127.0.0.1", Port: s.Port(), Security: security,
		Username: "user", Password: "s3cret!", From: "owohost@example.com", To: []string{"admin@example.com", "ops@example.com"},
	}
}

func portString(s *smtpServer) string { return strconv.Itoa(s.Port()) }

// angle returns what is between the angle brackets of a MAIL or RCPT command.
func angle(line string) string {
	open, close := strings.Index(line, "<"), strings.Index(line, ">")
	if open < 0 || close < open {
		return ""
	}
	return line[open+1 : close]
}
