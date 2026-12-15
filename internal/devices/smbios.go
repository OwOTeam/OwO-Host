package devices

import (
	"encoding/binary"
	"strings"
)

// Firmware is what the SMBIOS table says about the machine. Serial numbers and UUIDs are left
// out on purpose: the table is root-only on Linux for them, and the page does not need them.
type Firmware struct {
	System     Part        `json:"system"`
	Board      Part        `json:"board"`
	BIOS       BIOS        `json:"bios"`
	Processors []Processor `json:"processors"`
	Slots      int         `json:"slots"`
	Modules    []Module    `json:"modules"`
}

// Part is a component's maker, model and revision.
type Part struct {
	Manufacturer string `json:"manufacturer,omitempty"`
	Product      string `json:"product,omitempty"`
	Version      string `json:"version,omitempty"`
}

type BIOS struct {
	Vendor  string `json:"vendor,omitempty"`
	Version string `json:"version,omitempty"`
	Date    string `json:"date,omitempty"`
}

// Processor is one populated CPU socket. Speeds are in MHz as the firmware reports them:
// CurrentMHz is the clock it booted at, usually the base clock.
type Processor struct {
	Socket     string `json:"socket,omitempty"`
	Model      string `json:"model,omitempty"`
	MaxMHz     int    `json:"maxMHz,omitempty"`
	CurrentMHz int    `json:"currentMHz,omitempty"`
	Cores      int    `json:"cores,omitempty"`
	Threads    int    `json:"threads,omitempty"`
}

// Module is one installed memory module. Speeds are in MT/s.
type Module struct {
	Slot          string `json:"slot,omitempty"`
	Bytes         uint64 `json:"bytes"`
	Type          string `json:"type,omitempty"`
	FormFactor    string `json:"formFactor,omitempty"`
	Speed         int    `json:"speed,omitempty"`
	ConfiguredMTs int    `json:"configuredSpeed,omitempty"`
	Manufacturer  string `json:"manufacturer,omitempty"`
	PartNumber    string `json:"partNumber,omitempty"`
}

// structure is one SMBIOS record: its formatted bytes (header included) and its strings.
type structure struct {
	kind    byte
	data    []byte
	strings []string
}

func (s structure) byteAt(offset int) (byte, bool) {
	if offset >= len(s.data) {
		return 0, false
	}
	return s.data[offset], true
}

func (s structure) word(offset int) int {
	if offset+2 > len(s.data) {
		return 0
	}
	return int(binary.LittleEndian.Uint16(s.data[offset:]))
}

func (s structure) dword(offset int) uint64 {
	if offset+4 > len(s.data) {
		return 0
	}
	return uint64(binary.LittleEndian.Uint32(s.data[offset:]))
}

// text returns the string a byte at offset points to, without the placeholders vendors leave in.
func (s structure) text(offset int) string {
	i, ok := s.byteAt(offset)
	if !ok || i == 0 || int(i) > len(s.strings) {
		return ""
	}
	return clean(s.strings[i-1])
}

// clean drops the placeholders board vendors leave in unused fields.
func clean(value string) string {
	value = strings.TrimSpace(value)
	switch strings.ToLower(value) {
	case "to be filled by o.e.m.", "default string", "not specified", "unknown", "none", "n/a",
		"system manufacturer", "system product name", "system version", "undefined", "not available":
		return ""
	}
	return value
}

// splitStructures walks the raw table: Linux's /sys/firmware/dmi/tables/DMI, or Windows'
// GetSystemFirmwareTable data after its 8-byte header. It stops at the end marker or at a
// structure that runs past the end.
func splitStructures(table []byte) []structure {
	var out []structure
	for len(table) >= 4 {
		length := int(table[1])
		if length < 4 || length > len(table) {
			break
		}
		s := structure{kind: table[0], data: table[:length]}
		rest := table[length:]
		end := 0
		for {
			if end+1 >= len(rest) {
				return append(out, s)
			}
			if rest[end] == 0 && rest[end+1] == 0 {
				break
			}
			end++
		}
		if end > 0 {
			s.strings = strings.Split(string(rest[:end]), "\x00")
		}
		out = append(out, s)
		if s.kind == 127 {
			break
		}
		table = rest[end+2:]
	}
	return out
}

var memoryTypes = map[byte]string{
	0x03: "DRAM", 0x0F: "SDRAM", 0x12: "DDR", 0x13: "DDR2", 0x14: "DDR2 FB-DIMM", 0x18: "DDR3",
	0x1A: "DDR4", 0x1B: "LPDDR", 0x1C: "LPDDR2", 0x1D: "LPDDR3", 0x1E: "LPDDR4", 0x20: "HBM",
	0x21: "HBM2", 0x22: "DDR5", 0x23: "LPDDR5", 0x24: "HBM3",
}

var formFactors = map[byte]string{0x09: "DIMM", 0x0D: "SODIMM", 0x0F: "FB-DIMM", 0x10: "Die"}

// ParseSMBIOS reads the parts of the table the device page shows.
func ParseSMBIOS(table []byte) Firmware {
	f := Firmware{Processors: []Processor{}, Modules: []Module{}}
	for _, s := range splitStructures(table) {
		switch s.kind {
		case 0:
			f.BIOS = BIOS{s.text(0x04), s.text(0x05), s.text(0x08)}
		case 1:
			f.System = Part{s.text(0x04), s.text(0x05), s.text(0x06)}
		case 2:
			f.Board = Part{s.text(0x04), s.text(0x05), s.text(0x06)}
		case 4:
			if status, _ := s.byteAt(0x18); status&0x40 == 0 {
				continue // empty socket
			}
			p := Processor{Socket: s.text(0x04), Model: s.text(0x10), MaxMHz: s.word(0x14), CurrentMHz: s.word(0x16)}
			if cores, ok := s.byteAt(0x23); ok {
				p.Cores = int(cores)
				if cores == 0xFF {
					p.Cores = s.word(0x2A)
				}
			}
			if threads, ok := s.byteAt(0x25); ok {
				p.Threads = int(threads)
				if threads == 0xFF {
					p.Threads = s.word(0x2E)
				}
			}
			f.Processors = append(f.Processors, p)
		case 16:
			// Only system memory arrays count; cache and flash arrays have other uses.
			if use, _ := s.byteAt(0x05); use == 0x03 {
				f.Slots += s.word(0x0D)
			}
		case 17:
			if m, ok := module(s); ok {
				f.Modules = append(f.Modules, m)
			}
		}
	}
	return f
}

// module reads a type 17 record; an empty slot reports size 0.
func module(s structure) (Module, bool) {
	size := s.word(0x0C)
	var bytes uint64
	switch {
	case size == 0 || size == 0xFFFF:
		return Module{}, false
	case size == 0x7FFF:
		bytes = (s.dword(0x1C) & 0x7FFFFFFF) << 20
	case size&0x8000 != 0:
		bytes = uint64(size&0x7FFF) << 10
	default:
		bytes = uint64(size) << 20
	}
	m := Module{Slot: s.text(0x10), Bytes: bytes, Manufacturer: s.text(0x17), PartNumber: s.text(0x1A)}
	if kind, ok := s.byteAt(0x12); ok {
		m.Type = memoryTypes[kind]
	}
	if form, ok := s.byteAt(0x0E); ok {
		m.FormFactor = formFactors[form]
	}
	m.Speed = speed(s, 0x15, 0x54)
	m.ConfiguredMTs = speed(s, 0x20, 0x58)
	return m, true
}

// speed reads a 16-bit speed, or its 32-bit extension when the short field is full.
func speed(s structure, short, long int) int {
	v := s.word(short)
	if v == 0xFFFF {
		return int(s.dword(long))
	}
	return v
}
