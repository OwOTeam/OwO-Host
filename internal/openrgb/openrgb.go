// Package openrgb talks to an OpenRGB SDK server (openrgb --server, TCP 6742 by default).
// It speaks protocol version 3, which every OpenRGB release since 0.7 understands.
package openrgb

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// DefaultAddress is where openrgb --server listens unless told otherwise.
const DefaultAddress = "127.0.0.1:6742"

const (
	protocolVersion = 3

	pktControllerCount = 0
	pktControllerData  = 1
	pktProtocolVersion = 40
	pktClientName      = 50
	pktUpdateLEDs      = 1050
	pktUpdateMode      = 1101

	// Whatever listens on the port may answer: more devices or longer replies are not OpenRGB.
	maxDevices = 256
	maxReply   = 1 << 20

	// ModeColorsPerLED: the colours are the LEDs' own; ModeColorsModeSpecific: the mode carries them.
	ModeColorsPerLED       = 1
	ModeColorsModeSpecific = 2
)

// ErrBadReply means the server sent something this client cannot read.
var ErrBadReply = errors.New("openrgb: unreadable reply")

type Color struct{ R, G, B uint8 }

func (c Color) Hex() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

type Mode struct {
	Name                                    string
	Value                                   int32
	Flags, SpeedMin, SpeedMax               uint32
	BrightnessMin, BrightnessMax            uint32
	ColorsMin, ColorsMax, Speed, Brightness uint32
	Direction, ColorMode                    uint32
	Colors                                  []Color
}

type Zone struct {
	Name                        string
	Type                        int32
	LEDsMin, LEDsMax, LEDsCount uint32
	// Height and Width are zero unless the zone is a matrix; Matrix then holds LED indexes row by row,
	// 0xFFFFFFFF where there is no LED.
	Height, Width uint32
	Matrix        []uint32
}

type Device struct {
	Index                                                int
	Type                                                 int32
	Name, Vendor, Description, Version, Serial, Location string
	Modes                                                []Mode
	ActiveMode                                           int
	Zones                                                []Zone
	LEDs                                                 []string
	Colors                                               []Color
}

// Client is one connection. It is not safe for concurrent use.
type Client struct{ conn net.Conn }

// Dial connects and agrees on the protocol. The context bounds the whole session.
func Dial(ctx context.Context, address string) (*Client, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(10 * time.Second)
	}
	conn.SetDeadline(deadline)
	c := &Client{conn}
	if _, err := c.request(pktProtocolVersion, 0, u32(protocolVersion)); err != nil {
		conn.Close()
		return nil, fmt.Errorf("openrgb: protocol: %w", err)
	}
	if err := c.send(pktClientName, 0, []byte("OwO! Host\x00")); err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}

func (c *Client) Close() error { return c.conn.Close() }

// Devices lists every controller the server knows.
func (c *Client) Devices() ([]Device, error) {
	reply, err := c.request(pktControllerCount, 0, nil)
	if err != nil {
		return nil, err
	}
	if len(reply) < 4 {
		return nil, ErrBadReply
	}
	count := binary.LittleEndian.Uint32(reply)
	if count > maxDevices {
		return nil, ErrBadReply
	}
	var devices []Device
	for i := range int(count) {
		data, err := c.request(pktControllerData, uint32(i), u32(protocolVersion))
		if err != nil {
			return nil, err
		}
		d, err := parseDevice(data)
		if err != nil {
			return nil, fmt.Errorf("device %d: %w", i, err)
		}
		d.Index = i
		devices = append(devices, d)
	}
	return devices, nil
}

// SetMode makes mode index the device's active mode with the settings in m.
func (c *Client) SetMode(device, index int, m Mode) error {
	var body bytes.Buffer
	body.Write(u32(0)) // size, filled in below
	binary.Write(&body, binary.LittleEndian, int32(index))
	writeMode(&body, m)
	data := body.Bytes()
	binary.LittleEndian.PutUint32(data, uint32(len(data)))
	return c.send(pktUpdateMode, uint32(device), data)
}

// SetLEDs sets every LED of the device; colors must have one entry per LED.
func (c *Client) SetLEDs(device int, colors []Color) error {
	var body bytes.Buffer
	body.Write(u32(uint32(4 + 2 + 4*len(colors))))
	binary.Write(&body, binary.LittleEndian, uint16(len(colors)))
	for _, col := range colors {
		body.Write([]byte{col.R, col.G, col.B, 0})
	}
	return c.send(pktUpdateLEDs, uint32(device), body.Bytes())
}

func (c *Client) send(id, device uint32, body []byte) error {
	header := make([]byte, 16)
	copy(header, "ORGB")
	binary.LittleEndian.PutUint32(header[4:], device)
	binary.LittleEndian.PutUint32(header[8:], id)
	binary.LittleEndian.PutUint32(header[12:], uint32(len(body)))
	_, err := c.conn.Write(append(header, body...))
	return err
}

// request sends a packet and returns the body of the reply with the same id. The server may slip in
// notices (such as "device list changed") first; they are skipped.
func (c *Client) request(id, device uint32, body []byte) ([]byte, error) {
	if err := c.send(id, device, body); err != nil {
		return nil, err
	}
	header := make([]byte, 16)
	for {
		if _, err := io.ReadFull(c.conn, header); err != nil {
			return nil, err
		}
		if string(header[:4]) != "ORGB" {
			return nil, ErrBadReply
		}
		size := binary.LittleEndian.Uint32(header[12:])
		if size > maxReply {
			return nil, ErrBadReply
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(c.conn, data); err != nil {
			return nil, err
		}
		if binary.LittleEndian.Uint32(header[8:]) == id {
			return data, nil
		}
	}
}

func u32(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }

func writeMode(b *bytes.Buffer, m Mode) {
	writeString(b, m.Name)
	for _, v := range []any{m.Value, m.Flags, m.SpeedMin, m.SpeedMax, m.BrightnessMin, m.BrightnessMax,
		m.ColorsMin, m.ColorsMax, m.Speed, m.Brightness, m.Direction, m.ColorMode, uint16(len(m.Colors))} {
		binary.Write(b, binary.LittleEndian, v)
	}
	for _, col := range m.Colors {
		b.Write([]byte{col.R, col.G, col.B, 0})
	}
}

func writeString(b *bytes.Buffer, s string) {
	binary.Write(b, binary.LittleEndian, uint16(len(s)+1))
	b.WriteString(s)
	b.WriteByte(0)
}
