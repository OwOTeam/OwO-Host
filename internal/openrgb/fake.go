package openrgb

import (
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync"
)

// Fake is an in-memory OpenRGB server for tests and the development panel.
type Fake struct {
	mu      sync.Mutex
	devices []Device
}

// NewFake serves devices: two RAM sticks and a cooler with a ring of LEDs.
func NewFake() *Fake {
	modes := func(extra ...Mode) []Mode {
		return append([]Mode{
			{Name: "Direct", ColorMode: ModeColorsPerLED},
			{Name: "Static", ColorMode: ModeColorsModeSpecific, ColorsMin: 1, ColorsMax: 1, Colors: []Color{{255, 0, 0}}},
			{Name: "Rainbow Wave", ColorMode: 0, SpeedMax: 4, Speed: 2},
		}, extra...)
	}
	ram := func(slot string) Device {
		leds := make([]string, 10)
		for i := range leds {
			leds[i] = "LED"
		}
		return Device{Type: 1, Name: "Corsair Vengeance RGB Pro DDR4", Vendor: "Corsair", Location: "I2C: /dev/i2c-0, address " + slot,
			Modes: modes(), ActiveMode: 2, Zones: []Zone{{Name: "DRAM", LEDsMin: 10, LEDsMax: 10, LEDsCount: 10}},
			LEDs: leds, Colors: rainbow(10)}
	}
	ring := make([]string, 16)
	for i := range ring {
		ring[i] = "Ring LED"
	}
	return &Fake{devices: []Device{
		ram("0x58"), ram("0x5A"),
		{Type: 3, Name: "NZXT Kraken X63", Vendor: "NZXT", Location: "HID: /dev/hidraw3",
			Modes: modes(Mode{Name: "Off"}), ActiveMode: 1,
			Zones: []Zone{{Name: "Pump ring", LEDsMin: 16, LEDsMax: 16, LEDsCount: 16}},
			LEDs:  ring, Colors: rainbow(16)},
	}}
}

func rainbow(n int) []Color {
	out := make([]Color, n)
	for i := range out {
		h := i * 6 * 255 / n
		x := uint8(h % 255)
		switch h / 255 {
		case 0:
			out[i] = Color{255, x, 0}
		case 1:
			out[i] = Color{255 - x, 255, 0}
		case 2:
			out[i] = Color{0, 255, x}
		case 3:
			out[i] = Color{0, 255 - x, 255}
		case 4:
			out[i] = Color{x, 0, 255}
		default:
			out[i] = Color{255, 0, 255 - x}
		}
	}
	return out
}

// Serve answers connections until the listener closes.
func (f *Fake) Serve(l net.Listener) error {
	for {
		conn, err := l.Accept()
		if err != nil {
			return err
		}
		go f.handle(conn)
	}
}

func (f *Fake) handle(conn net.Conn) {
	defer conn.Close()
	reply := &Client{conn}
	header := make([]byte, 16)
	for {
		if _, err := io.ReadFull(conn, header); err != nil || string(header[:4]) != "ORGB" {
			return
		}
		device := int(binary.LittleEndian.Uint32(header[4:]))
		id := binary.LittleEndian.Uint32(header[8:])
		body := make([]byte, binary.LittleEndian.Uint32(header[12:])&0xFFFFF)
		if _, err := io.ReadFull(conn, body); err != nil {
			return
		}
		f.mu.Lock()
		var answer []byte
		switch id {
		case pktProtocolVersion:
			answer = u32(protocolVersion)
		case pktControllerCount:
			answer = u32(uint32(len(f.devices)))
		case pktControllerData:
			if device < len(f.devices) {
				answer = encodeDevice(f.devices[device])
			}
		case pktUpdateMode:
			if device < len(f.devices) {
				r := &reader{data: body}
				r.u32()
				index := int(r.i32())
				m := r.mode()
				if d := &f.devices[device]; !r.bad && index < len(d.Modes) {
					d.ActiveMode, d.Modes[index] = index, m
					switch {
					case strings.EqualFold(m.Name, "Off"):
						fill(d.Colors, Color{})
					case m.ColorMode == ModeColorsModeSpecific && len(m.Colors) > 0:
						fill(d.Colors, m.Colors[0])
					}
				}
			}
		case pktUpdateLEDs:
			if device < len(f.devices) {
				r := &reader{data: body}
				r.u32()
				if colors := r.colors(); !r.bad && len(colors) == len(f.devices[device].Colors) {
					copy(f.devices[device].Colors, colors)
				}
			}
		}
		f.mu.Unlock()
		if answer != nil && reply.send(id, uint32(device), answer) != nil {
			return
		}
	}
}

func fill(colors []Color, c Color) {
	for i := range colors {
		colors[i] = c
	}
}
