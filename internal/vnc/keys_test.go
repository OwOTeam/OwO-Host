package vnc

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"
)

func TestPressKey(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	got := make(chan []byte, 1)
	go func() {
		Greet(server)
		rest := make([]byte, 1)
		io.ReadFull(server, rest) // ClientInit
		server.Write(append(make([]byte, 23), 2, 'v', 'm'))
		keys := make([]byte, 32)
		io.ReadFull(server, keys)
		got <- append(rest, keys...)
	}()
	if err := PressKey(client, "", KeyX, time.Millisecond, 2); err != nil {
		t.Fatal(err)
	}
	press := []byte{4, 1, 0, 0, 0, 0, 0, 0x78, 4, 0, 0, 0, 0, 0, 0, 0x78}
	if want := append([]byte{1}, append(press, press...)...); !bytes.Equal(<-got, want) {
		t.Fatal("unexpected messages")
	}
}
