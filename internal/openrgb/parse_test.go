package openrgb

import (
	"context"
	"errors"
	"io"
	"net"
	"reflect"
	"testing"
)

func TestDeviceRoundTrip(t *testing.T) {
	d := Device{Type: 5, Name: "Keyboard", Vendor: "V", Location: "HID",
		Modes:      []Mode{{Name: "Direct", ColorMode: ModeColorsPerLED, Colors: []Color{}}, {Name: "Static", ColorMode: ModeColorsModeSpecific, ColorsMin: 1, ColorsMax: 1, Colors: []Color{{1, 2, 3}}}},
		ActiveMode: 1,
		Zones:      []Zone{{Name: "Keys", LEDsCount: 3, Height: 2, Width: 2, Matrix: []uint32{0, 1, 2, 0xFFFFFFFF}}},
		LEDs:       []string{"A", "B", "C"}, Colors: []Color{{9, 8, 7}, {0, 0, 0}, {255, 255, 255}}}
	got, err := parseDevice(encodeDevice(d))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, d) {
		t.Fatalf("got %+v\nwant %+v", got, d)
	}
	data := encodeDevice(d)
	for _, n := range []int{0, 10, len(data) / 2, len(data) - 1} {
		if _, err := parseDevice(data[:n]); err != ErrBadReply {
			t.Errorf("truncated at %d: %v", n, err)
		}
	}
}

// Any program can listen on OpenRGB's port. One that claims four billion devices, or an endless
// reply, must be refused before memory is set aside for it.
func TestAStrangerOnThePortIsRefused(t *testing.T) {
	for what, answer := range map[string]func(c *Client){
		"count": func(c *Client) { c.send(pktControllerCount, 0, u32(0xFFFFFFFF)) },
		"size": func(c *Client) {
			header := append([]byte("ORGB"), make([]byte, 8)...)
			c.conn.Write(append(header, u32(0xFFFFFFFF)...))
		},
	} {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			c := &Client{conn}
			c.send(pktProtocolVersion, 0, u32(protocolVersion))
			answer(c)
			io.Copy(io.Discard, conn)
		}()
		c, err := Dial(context.Background(), l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Devices(); !errors.Is(err, ErrBadReply) {
			t.Errorf("%s: %v", what, err)
		}
		c.Close()
		l.Close()
	}
}
