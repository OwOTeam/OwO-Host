package vnc

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"testing"
)

func TestResponseMatchesDES(t *testing.T) {
	var challenge [16]byte
	for i := range challenge {
		challenge[i] = byte(i)
	}
	// From openssl des-ecb with the bit-reversed key; the same answer VMware accepted.
	if got := hex.EncodeToString(Response("abc12345", challenge)); got != "49fac1c36117f60806b4ab650b994141" {
		t.Fatalf("response %s", got)
	}
	// Only the first 8 bytes count.
	if hex.EncodeToString(Response("abc123456789", challenge)) != "49fac1c36117f60806b4ab650b994141" {
		t.Fatal("bytes past the eighth changed the response")
	}
}

// server plays a VNC server that asks for secret, or hangs up on a wrong one as VMware does.
func server(t *testing.T, conn net.Conn, secret string, types ...byte) {
	t.Helper()
	defer conn.Close()
	io.WriteString(conn, version)
	if expectVersion(conn) != nil {
		return
	}
	conn.Write(append([]byte{byte(len(types))}, types...))
	var chosen [1]byte
	if _, err := io.ReadFull(conn, chosen[:]); err != nil {
		return
	}
	if chosen[0] == password {
		challenge := [16]byte{9, 8, 7}
		conn.Write(challenge[:])
		answer := make([]byte, 16)
		io.ReadFull(conn, answer)
		if string(answer) != string(Response(secret, challenge)) {
			return
		}
	}
	binary.Write(conn, binary.BigEndian, uint32(0))
	conn.Write([]byte("after"))
}

func TestLogin(t *testing.T) {
	cases := []struct {
		name, password string
		types          []byte
		want           error
	}{
		{"right password", "s3cret", []byte{password}, nil},
		{"wrong password", "nope", []byte{password}, ErrAuth},
		{"no password needed", "", []byte{none}, nil},
		{"password preferred", "s3cret", []byte{none, password}, nil},
		{"unknown security", "s3cret", []byte{16}, ErrProtocol},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			client, far := net.Pipe()
			defer client.Close()
			go server(t, far, "s3cret", c.types...)
			err := Login(client, c.password)
			if !errors.Is(err, c.want) {
				t.Fatalf("Login = %v, want %v", err, c.want)
			}
			if err == nil {
				// The rest of the session follows unchanged.
				rest := make([]byte, 5)
				if _, err := io.ReadFull(client, rest); err != nil || string(rest) != "after" {
					t.Fatalf("after login read %q, %v", rest, err)
				}
			}
		})
	}
}

func TestLoginRefusedWithReason(t *testing.T) {
	client, far := net.Pipe()
	defer client.Close()
	go func() {
		defer far.Close()
		io.WriteString(far, version)
		expectVersion(far)
		far.Write([]byte{0})
		binary.Write(far, binary.BigEndian, uint32(4))
		far.Write([]byte("busy"))
	}()
	if err := Login(client, "x"); !errors.Is(err, ErrProtocol) || err.Error() != "vnc: unexpected handshake: busy" {
		t.Fatalf("Login = %v", err)
	}
}

func TestGreetOffersNoAuthentication(t *testing.T) {
	panel, browser := net.Pipe()
	defer panel.Close()
	done := make(chan error, 1)
	go func() { done <- Greet(panel) }()
	// The browser's side, as noVNC does it.
	if err := expectVersion(browser); err != nil {
		t.Fatal(err)
	}
	io.WriteString(browser, version)
	types := make([]byte, 2)
	io.ReadFull(browser, types)
	if types[0] != 1 || types[1] != none {
		t.Fatalf("security types %v", types)
	}
	browser.Write([]byte{none})
	var result uint32
	binary.Read(browser, binary.BigEndian, &result)
	if err := <-done; err != nil || result != 0 {
		t.Fatalf("Greet = %v, result %d", err, result)
	}
}

func TestGreetRefusesOtherVersions(t *testing.T) {
	panel, browser := net.Pipe()
	defer panel.Close()
	go func() {
		expectVersion(browser)
		io.WriteString(browser, "RFB 003.003\n")
	}()
	if err := Greet(panel); !errors.Is(err, ErrProtocol) {
		t.Fatalf("Greet = %v", err)
	}
}
