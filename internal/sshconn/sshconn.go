// Package sshconn opens an interactive shell on another host over SSH. The first connection to a
// host shows its key fingerprint for the administrator to confirm; a key that later changes is
// refused, as OpenSSH does.
package sshconn

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// UnknownHost means the host's key has not been confirmed yet.
type UnknownHost struct{ Fingerprint, KeyType string }

func (e *UnknownHost) Error() string { return "unknown host key " + e.Fingerprint }

// ChangedHost means the host now shows a different key than the confirmed one.
type ChangedHost struct{ Fingerprint, Expected string }

func (e *ChangedHost) Error() string { return "host key changed to " + e.Fingerprint }

// ErrAuth means the server refused the key or password.
var ErrAuth = errors.New("authentication failed")

// Target is where to connect and how to prove who we are.
type Target struct {
	Host     string
	Port     int
	User     string
	Signer   ssh.Signer // a stored key, or nil
	Password string     // typed for this connection only, or ""
	// Trust is a fingerprint the administrator has just confirmed for a host seen for the first time.
	Trust string
}

// Dial connects and starts a login shell on a terminal of the given size. knownHosts is the file of
// confirmed host keys; it is created when missing.
func Dial(ctx context.Context, t Target, knownHosts string, cols, rows int) (*Session, error) {
	var methods []ssh.AuthMethod
	if t.Signer != nil {
		methods = append(methods, ssh.PublicKeys(t.Signer))
	}
	if t.Password != "" {
		methods = append(methods, ssh.Password(t.Password))
	}
	address := net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
	config := &ssh.ClientConfig{
		User:            t.User,
		Auth:            methods,
		HostKeyCallback: hostKeys(knownHosts, t.Trust),
		Timeout:         10 * time.Second,
	}
	var d net.Dialer
	raw, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		raw.SetDeadline(deadline)
	}
	conn, chans, reqs, err := ssh.NewClientConn(raw, address, config)
	if err != nil {
		raw.Close()
		var unknown *UnknownHost
		var changed *ChangedHost
		switch {
		case errors.As(err, &unknown):
			return nil, unknown
		case errors.As(err, &changed):
			return nil, changed
		}
		var refused *ssh.ServerAuthError
		if errors.As(err, &refused) || isAuthFailure(err) {
			return nil, ErrAuth
		}
		return nil, err
	}
	client := ssh.NewClient(conn, chans, reqs)
	s, err := start(client, cols, rows)
	if err != nil {
		client.Close()
		return nil, err
	}
	raw.SetDeadline(time.Time{}) // the shell may stay open; opening it may not take forever
	return s, nil
}

// x/crypto/ssh reports a refused login as a plain error; this is its wording.
func isAuthFailure(err error) bool {
	return strings.Contains(err.Error(), "unable to authenticate") || strings.Contains(err.Error(), "no supported methods remain")
}

var knownMu sync.Mutex

func hostKeys(file, trust string) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		knownMu.Lock()
		defer knownMu.Unlock()
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_RDONLY, 0o600)
		if err != nil {
			return err
		}
		f.Close()
		check, err := knownhosts.New(file)
		if err != nil {
			return err
		}
		err = check(hostname, remote, key)
		var mismatch *knownhosts.KeyError
		if err == nil || !errors.As(err, &mismatch) {
			return err
		}
		fingerprint := ssh.FingerprintSHA256(key)
		if len(mismatch.Want) > 0 {
			return &ChangedHost{Fingerprint: fingerprint, Expected: ssh.FingerprintSHA256(mismatch.Want[0].Key)}
		}
		if trust != fingerprint {
			return &UnknownHost{Fingerprint: fingerprint, KeyType: key.Type()}
		}
		line := knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key)
		out, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = fmt.Fprintln(out, line)
		return err
	}
}

// Session is a shell on the remote host.
type Session struct {
	client  *ssh.Client
	session *ssh.Session
	stdin   io.WriteCloser
	output  *io.PipeReader
	once    sync.Once
}

func start(client *ssh.Client, cols, rows int) (*Session, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 38400, ssh.TTY_OP_OSPEED: 38400}
	if err := session.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		session.Close()
		return nil, err
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		session.Close()
		return nil, err
	}
	reader, writer := io.Pipe()
	session.Stdout, session.Stderr = writer, writer
	if err := session.Shell(); err != nil {
		session.Close()
		return nil, err
	}
	s := &Session{client: client, session: session, stdin: stdin, output: reader}
	go func() {
		session.Wait()
		writer.Close() // Read now returns io.EOF
	}()
	return s, nil
}

func (s *Session) Read(b []byte) (int, error)  { return s.output.Read(b) }
func (s *Session) Write(b []byte) (int, error) { return s.stdin.Write(b) }

func (s *Session) Resize(cols, rows int) error {
	return s.session.WindowChange(min(max(rows, 1), 500), min(max(cols, 2), 1000))
}

func (s *Session) Close() error {
	s.once.Do(func() {
		// The connection first: ending the shell properly writes to it, and a host that has stopped
		// reading would keep that waiting for ever.
		s.client.Close()
		s.session.Close()
		s.output.Close()
	})
	return nil
}
