package openrgb

import (
	"bytes"
	"encoding/binary"
)

// reader reads little-endian fields and remembers the first overrun.
type reader struct {
	data []byte
	bad  bool
}

func (r *reader) take(n int) []byte {
	if r.bad || n > len(r.data) {
		r.bad = true
		return make([]byte, n)
	}
	b := r.data[:n]
	r.data = r.data[n:]
	return b
}

func (r *reader) u16() uint16 { return binary.LittleEndian.Uint16(r.take(2)) }
func (r *reader) u32() uint32 { return binary.LittleEndian.Uint32(r.take(4)) }
func (r *reader) i32() int32  { return int32(r.u32()) }

func (r *reader) str() string {
	return string(bytes.TrimRight(r.take(int(r.u16())), "\x00"))
}

func (r *reader) colors() []Color {
	n := int(r.u16())
	if n > len(r.data)/4 {
		r.bad = true
		return nil
	}
	out := make([]Color, n)
	for i := range out {
		b := r.take(4)
		out[i] = Color{b[0], b[1], b[2]}
	}
	return out
}

func (r *reader) mode() Mode {
	m := Mode{Name: r.str(), Value: r.i32(), Flags: r.u32(), SpeedMin: r.u32(), SpeedMax: r.u32(),
		BrightnessMin: r.u32(), BrightnessMax: r.u32(), ColorsMin: r.u32(), ColorsMax: r.u32(),
		Speed: r.u32(), Brightness: r.u32(), Direction: r.u32(), ColorMode: r.u32()}
	m.Colors = r.colors()
	return m
}

// parseDevice reads a controller description in protocol version 3.
func parseDevice(data []byte) (Device, error) {
	r := &reader{data: data}
	r.u32() // size
	d := Device{Type: r.i32(), Name: r.str(), Vendor: r.str(), Description: r.str(), Version: r.str(), Serial: r.str(), Location: r.str()}
	modes := int(r.u16())
	d.ActiveMode = int(r.i32())
	for range modes {
		if r.bad {
			break
		}
		d.Modes = append(d.Modes, r.mode())
	}
	zones := int(r.u16())
	for range zones {
		if r.bad {
			break
		}
		z := Zone{Name: r.str(), Type: r.i32(), LEDsMin: r.u32(), LEDsMax: r.u32(), LEDsCount: r.u32()}
		if r.u16() > 0 {
			z.Height, z.Width = r.u32(), r.u32()
			if uint64(z.Height)*uint64(z.Width) > uint64(len(r.data)/4) {
				r.bad = true
				break
			}
			z.Matrix = make([]uint32, z.Height*z.Width)
			for i := range z.Matrix {
				z.Matrix[i] = r.u32()
			}
		}
		d.Zones = append(d.Zones, z)
	}
	leds := int(r.u16())
	for range leds {
		if r.bad {
			break
		}
		d.LEDs = append(d.LEDs, r.str())
		r.u32() // value
	}
	d.Colors = r.colors()
	if r.bad {
		return Device{}, ErrBadReply
	}
	return d, nil
}

// encodeDevice is parseDevice in reverse; the fake server uses it.
func encodeDevice(d Device) []byte {
	var b bytes.Buffer
	b.Write(u32(0))
	binary.Write(&b, binary.LittleEndian, d.Type)
	for _, s := range []string{d.Name, d.Vendor, d.Description, d.Version, d.Serial, d.Location} {
		writeString(&b, s)
	}
	binary.Write(&b, binary.LittleEndian, uint16(len(d.Modes)))
	binary.Write(&b, binary.LittleEndian, int32(d.ActiveMode))
	for _, m := range d.Modes {
		writeMode(&b, m)
	}
	binary.Write(&b, binary.LittleEndian, uint16(len(d.Zones)))
	for _, z := range d.Zones {
		writeString(&b, z.Name)
		for _, v := range []any{z.Type, z.LEDsMin, z.LEDsMax, z.LEDsCount} {
			binary.Write(&b, binary.LittleEndian, v)
		}
		if z.Width == 0 {
			b.Write([]byte{0, 0})
			continue
		}
		binary.Write(&b, binary.LittleEndian, uint16(8+4*len(z.Matrix)))
		b.Write(u32(z.Height))
		b.Write(u32(z.Width))
		for _, v := range z.Matrix {
			b.Write(u32(v))
		}
	}
	binary.Write(&b, binary.LittleEndian, uint16(len(d.LEDs)))
	for i, name := range d.LEDs {
		writeString(&b, name)
		b.Write(u32(uint32(i)))
	}
	binary.Write(&b, binary.LittleEndian, uint16(len(d.Colors)))
	for _, c := range d.Colors {
		b.Write([]byte{c.R, c.G, c.B, 0})
	}
	data := b.Bytes()
	binary.LittleEndian.PutUint32(data, uint32(len(data)))
	return data
}
