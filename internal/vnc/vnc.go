// Package vnc speaks the opening of the RFB protocol (RFC 6143, version 3.8): enough to sign in to
// a VNC server with its password, and to greet a client that need not know the password. After
// either, the connection carries the client's ClientInit and the rest of the session unchanged.
package vnc

import (
	"bytes"
	"crypto/des"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
)

const (
	version  = "RFB 003.008\n"
	none     = 1
	password = 2
)

var (
	ErrAuth     = errors.New("vnc: password refused")
	ErrProtocol = errors.New("vnc: unexpected handshake")
)

// Login signs in to the server at the other end of conn.
func Login(conn io.ReadWriter, secret string) error {
	if err := expectVersion(conn); err != nil {
		return err
	}
	if _, err := io.WriteString(conn, version); err != nil {
		return err
	}
	var count [1]byte
	if _, err := io.ReadFull(conn, count[:]); err != nil {
		return err
	}
	if count[0] == 0 {
		return fmt.Errorf("%w: %s", ErrProtocol, reason(conn))
	}
	types := make([]byte, count[0])
	if _, err := io.ReadFull(conn, types); err != nil {
		return err
	}
	switch {
	case slices.Contains(types, password):
		if _, err := conn.Write([]byte{password}); err != nil {
			return err
		}
		var challenge [16]byte
		if _, err := io.ReadFull(conn, challenge[:]); err != nil {
			return err
		}
		if _, err := conn.Write(Response(secret, challenge)); err != nil {
			return err
		}
	case slices.Contains(types, none):
		if _, err := conn.Write([]byte{none}); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%w: security types %v", ErrProtocol, types)
	}
	var result uint32
	if err := binary.Read(conn, binary.BigEndian, &result); err != nil {
		// VMware hangs up on a wrong password instead of answering.
		if errors.Is(err, io.EOF) {
			return ErrAuth
		}
		return err
	}
	if result != 0 {
		return fmt.Errorf("%w: %s", ErrAuth, reason(conn))
	}
	return nil
}

// Greet plays the server's part toward a client and offers it no authentication.
func Greet(conn io.ReadWriter) error {
	if _, err := io.WriteString(conn, version); err != nil {
		return err
	}
	if err := expectVersion(conn); err != nil {
		return err
	}
	if _, err := conn.Write([]byte{1, none}); err != nil {
		return err
	}
	var chosen [1]byte
	if _, err := io.ReadFull(conn, chosen[:]); err != nil {
		return err
	}
	if chosen[0] != none {
		return ErrProtocol
	}
	_, err := conn.Write([]byte{0, 0, 0, 0})
	return err
}

// Response answers a VNC authentication challenge: DES with the password's first 8 bytes as the
// key, each key byte bit-reversed as the original VNC code did.
func Response(secret string, challenge [16]byte) []byte {
	var key [8]byte
	copy(key[:], secret)
	for i, b := range key {
		var r byte
		for bit := range 8 {
			r |= (b >> bit & 1) << (7 - bit)
		}
		key[i] = r
	}
	block, _ := des.NewCipher(key[:]) // only fails for a key that is not 8 bytes
	out := make([]byte, 16)
	block.Encrypt(out[:8], challenge[:8])
	block.Encrypt(out[8:], challenge[8:])
	return out
}

func expectVersion(r io.Reader) error {
	got := make([]byte, len(version))
	if _, err := io.ReadFull(r, got); err != nil {
		return err
	}
	if !bytes.Equal(got, []byte(version)) {
		return fmt.Errorf("%w: version %q", ErrProtocol, got)
	}
	return nil
}

// reason reads the text a server sends with a refusal; it stays empty if the server sent none.
func reason(r io.Reader) string {
	var n uint32
	if binary.Read(r, binary.BigEndian, &n) != nil || n > 1<<10 {
		return ""
	}
	text := make([]byte, n)
	io.ReadFull(r, text)
	return string(text)
}
