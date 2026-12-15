package devices

import (
	"encoding/binary"
	"reflect"
	"testing"
)

// record builds one SMBIOS structure of the given formatted length; set fills its fields.
func record(kind byte, length int, set func(b []byte), texts ...string) []byte {
	b := make([]byte, length)
	b[0], b[1] = kind, byte(length)
	if set != nil {
		set(b)
	}
	for _, s := range texts {
		b = append(b, s...)
		b = append(b, 0)
	}
	if len(texts) == 0 {
		b = append(b, 0)
	}
	return append(b, 0)
}

func word(b []byte, offset, v int) { binary.LittleEndian.PutUint16(b[offset:], uint16(v)) }

func TestParseSMBIOS(t *testing.T) {
	var table []byte
	add := func(r []byte) { table = append(table, r...) }
	add(record(0, 0x12, func(b []byte) { b[4], b[5], b[8] = 1, 2, 3 }, "American Megatrends Inc.", "1.80", "03/14/2024"))
	add(record(1, 0x1B, func(b []byte) { b[4], b[5], b[6] = 1, 2, 3 }, "Micro-Star", "To Be Filled By O.E.M.", "1.0"))
	add(record(2, 0x0F, func(b []byte) { b[4], b[5], b[6] = 1, 2, 0 }, "ASUSTeK COMPUTER INC.", "PRIME B760M-A"))
	add(record(4, 0x30, func(b []byte) {
		b[4], b[0x10], b[0x18], b[0x23], b[0x25] = 1, 2, 0x41, 14, 20
		word(b, 0x14, 4800)
		word(b, 0x16, 2500)
	}, "LGA1700", "13th Gen Intel(R) Core(TM) i5-13500"))
	add(record(4, 0x30, func(b []byte) { b[4] = 1 }, "CPU2")) // empty socket
	add(record(16, 0x17, func(b []byte) { b[5] = 0x03; word(b, 0x0D, 4) }))
	add(record(16, 0x17, func(b []byte) { b[5] = 0x0A; word(b, 0x0D, 1) })) // not system memory
	ddr5 := func(b []byte) {
		word(b, 0x0C, 16384)
		b[0x0E], b[0x10], b[0x12], b[0x17], b[0x1A] = 0x09, 1, 0x22, 2, 3
		word(b, 0x15, 5600)
		word(b, 0x20, 4800)
	}
	add(record(17, 0x28, ddr5, "DIMM_A1", "Kingston", "KF556C40-16 "))
	add(record(17, 0x28, func(b []byte) { b[0x10] = 1 }, "DIMM_A2")) // empty slot
	add(record(17, 0x28, func(b []byte) {
		word(b, 0x0C, 0x7FFF)
		binary.LittleEndian.PutUint32(b[0x1C:], 65536)
		b[0x12] = 0x1A
	}))
	add(record(127, 4, nil))
	add(record(2, 0x0F, func(b []byte) { b[4] = 1 }, "after the end"))

	got := ParseSMBIOS(table)
	want := Firmware{
		System:     Part{"Micro-Star", "", "1.0"},
		Board:      Part{"ASUSTeK COMPUTER INC.", "PRIME B760M-A", ""},
		BIOS:       BIOS{"American Megatrends Inc.", "1.80", "03/14/2024"},
		Processors: []Processor{{"LGA1700", "13th Gen Intel(R) Core(TM) i5-13500", 4800, 2500, 14, 20}},
		Slots:      4,
		Modules: []Module{
			{Slot: "DIMM_A1", Bytes: 16 << 30, Type: "DDR5", FormFactor: "DIMM", Speed: 5600, ConfiguredMTs: 4800, Manufacturer: "Kingston", PartNumber: "KF556C40-16"},
			{Bytes: 64 << 30, Type: "DDR4"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseSMBIOSStopsAtDamage(t *testing.T) {
	good := record(2, 0x0F, func(b []byte) { b[5] = 1 }, "Board")
	for _, table := range [][]byte{nil, {2}, {2, 0x40, 0, 0}, append(good[:len(good)-1:len(good)-1], 'x'), good[:6]} {
		ParseSMBIOS(table) // must not panic
	}
	if got := ParseSMBIOS(good).Board.Product; got != "Board" {
		t.Fatal(got)
	}
}
