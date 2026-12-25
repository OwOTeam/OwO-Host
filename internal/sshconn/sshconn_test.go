package sshconn

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// server is a tiny SSH server: password "right" or the given key logs in, and the shell prints a
// coloured greeting, the terminal size it was given, and echoes what it receives.
func server(t *testing.T, hostKey ssh.Signer, allowed ssh.PublicKey) string {
	t.Helper()
	config := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if string(p) == "right" {
				return nil, nil
			}
			return nil, errors.New("no")
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if allowed != nil && bytes.Equal(k.Marshal(), allowed.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("no")
		},
	}
	config.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(raw, config)
		}
	}()
	return ln.Addr().String()
}

func serve(raw net.Conn, config *ssh.ServerConfig) {
	_, chans, reqs, err := ssh.NewServerConn(raw, config)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		ch, requests, _ := nc.Accept()
		go func() {
			var cols, rows uint32
			for req := range requests {
				switch req.Type {
				case "pty-req":
					// string term, uint32 cols, uint32 rows, ...
					n := binary.BigEndian.Uint32(req.Payload)
					cols = binary.BigEndian.Uint32(req.Payload[4+n:])
					rows = binary.BigEndian.Uint32(req.Payload[8+n:])
					req.Reply(true, nil)
				case "window-change":
					cols, rows = binary.BigEndian.Uint32(req.Payload), binary.BigEndian.Uint32(req.Payload[4:])
					fmt.Fprintf(ch, "size %dx%d\r\n", cols, rows)
				case "shell":
					req.Reply(true, nil)
					fmt.Fprintf(ch, "\x1b[32mhello\x1b[0m size %dx%d\r\n", cols, rows)
					go func() {
						io.Copy(ch, ch) // echo
						ch.Close()
					}()
				default:
					req.Reply(false, nil)
				}
			}
		}()
	}
}

func key(t *testing.T) ssh.Signer {
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	s, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func target(t *testing.T, address string) Target {
	host, port, _ := net.SplitHostPort(address)
	var n int
	fmt.Sscan(port, &n)
	return Target{Host: host, Port: n, User: "admin"}
}

// readUntil reads until want appears.
func readUntil(t *testing.T, r io.Reader, want string) string {
	t.Helper()
	var got []byte
	buf := make([]byte, 256)
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(string(got), want) {
		if time.Now().After(deadline) {
			t.Fatalf("no %q in %q", want, got)
		}
		n, err := r.Read(buf)
		got = append(got, buf[:n]...)
		if err != nil {
			t.Fatalf("read: %v after %q", err, got)
		}
	}
	return string(got)
}

func TestFirstConnectionAsksThenRemembersTheHost(t *testing.T) {
	hostKey := key(t)
	address := server(t, hostKey, nil)
	known := filepath.Join(t.TempDir(), "known_hosts")
	ctx := context.Background()
	to := target(t, address)
	to.Password = "right"

	_, err := Dial(ctx, to, known, 80, 24)
	var unknown *UnknownHost
	if !errors.As(err, &unknown) || unknown.Fingerprint != ssh.FingerprintSHA256(hostKey.PublicKey()) {
		t.Fatalf("a new host must be confirmed first: %v", err)
	}
	to.Trust = "SHA256:someone-else"
	if _, err := Dial(ctx, to, known, 80, 24); !errors.As(err, &unknown) {
		t.Fatal("trusting another fingerprint does not trust this host", err)
	}
	to.Trust = unknown.Fingerprint
	s, err := Dial(ctx, to, known, 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	out := readUntil(t, s, "size 100x30")
	if !strings.Contains(out, "\x1b[32mhello") {
		t.Fatalf("colours pass through: %q", out)
	}
	s.Resize(120, 40)
	readUntil(t, s, "size 120x40")
	s.Write([]byte("ping"))
	readUntil(t, s, "ping")
	s.Close()

	// Now known: no confirmation needed.
	to.Trust = ""
	s, err = Dial(ctx, to, known, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}

func TestChangedHostKeyIsRefused(t *testing.T) {
	confirmed, impostor := key(t), key(t)
	address := server(t, impostor, nil)
	known := filepath.Join(t.TempDir(), "known_hosts")
	os.WriteFile(known, []byte(knownhosts.Line([]string{knownhosts.Normalize(address)}, confirmed.PublicKey())+"\n"), 0o600)
	to := target(t, address)
	to.Password = "right"
	to.Trust = ssh.FingerprintSHA256(impostor.PublicKey()) // even a confirmation does not override a change
	_, err := Dial(context.Background(), to, known, 80, 24)
	var changed *ChangedHost
	if !errors.As(err, &changed) || changed.Expected != ssh.FingerprintSHA256(confirmed.PublicKey()) {
		t.Fatalf("a changed key must be refused: %v", err)
	}
}

func TestKeysAndWrongPasswords(t *testing.T) {
	hostKey, client := key(t), key(t)
	address := server(t, hostKey, client.PublicKey())
	known := filepath.Join(t.TempDir(), "known_hosts")
	to := target(t, address)
	to.Trust = ssh.FingerprintSHA256(hostKey.PublicKey())
	to.Password = "wrong"
	if _, err := Dial(context.Background(), to, known, 80, 24); !errors.Is(err, ErrAuth) {
		t.Fatalf("got %v", err)
	}
	to.Password, to.Signer = "", client
	s, err := Dial(context.Background(), to, known, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}

// A host may accept the login and then never open the shell, for example with a stuck disk.
func TestAShellThatNeverOpensTimesOut(t *testing.T) {
	hostKey := key(t)
	config := &ssh.ServerConfig{NoClientAuth: true}
	config.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		raw, err := ln.Accept()
		if err != nil {
			return
		}
		if _, chans, _, err := ssh.NewServerConn(raw, config); err == nil {
			for range chans { // no answer
			}
		}
	}()
	to := target(t, ln.Addr().String())
	to.Trust = ssh.FingerprintSHA256(hostKey.PublicKey())
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := Dial(ctx, to, filepath.Join(t.TempDir(), "known_hosts"), 80, 24)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("no shell, but no error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting long after the limit")
	}
}

// full is a connection whose buffer is full once full is closed, because the host has stopped reading:
// a write waits until the connection is closed.
type full struct {
	net.Conn
	full, gone chan struct{}
	once       sync.Once
}

func (f *full) Write(p []byte) (int, error) {
	select {
	case <-f.full:
		<-f.gone
		return 0, net.ErrClosed
	default:
		return f.Conn.Write(p)
	}
}

func (f *full) Close() error {
	f.once.Do(func() { close(f.gone) })
	return f.Conn.Close()
}

func TestClosingDoesNotWaitForAHostThatStoppedReading(t *testing.T) {
	raw, err := net.Dial("tcp", server(t, key(t), nil))
	if err != nil {
		t.Fatal(err)
	}
	line := &full{Conn: raw, full: make(chan struct{}), gone: make(chan struct{})}
	defer line.Close()
	conn, chans, reqs, err := ssh.NewClientConn(line, "host", &ssh.ClientConfig{Auth: []ssh.AuthMethod{ssh.Password("right")}, HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	s, err := start(ssh.NewClient(conn, chans, reqs), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, s, "80x24")
	close(line.full)
	closed := make(chan struct{})
	go func() { s.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("Close waits for the host")
	}
}
