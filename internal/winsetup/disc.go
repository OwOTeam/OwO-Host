package winsetup

import (
	"encoding/binary"
	"strings"
)

// Disc returns an ISO 9660 image with the answer file in its root, where Windows Setup looks for it.
func Disc(answer []byte) []byte {
	const (
		volume, end, littleTable, bigTable, root, file = 16, 17, 18, 19, 20, 21
		tableSize                                      = 10
	)
	sectors := file + (len(answer)+sector-1)/sector
	image := make([]byte, sectors*sector)
	at := func(n int) []byte { return image[n*sector:] }
	record := func(name string, start, size int, dir bool) []byte {
		length := 33 + len(name)
		length += length % 2
		b := make([]byte, length)
		b[0] = byte(length)
		both32(b[2:], start)
		both32(b[10:], size)
		b[18], b[19], b[20] = 126, 1, 1 // recorded 2026-01-01; the date means nothing here
		if dir {
			b[25] = 2
		}
		both16(b[28:], 1)
		b[32] = byte(len(name))
		copy(b[33:], name)
		return b
	}

	v := at(volume)
	copy(v, "\x01CD001\x01")
	copy(v[8:], strings.Repeat(" ", 32))
	copy(v[40:], pad("OWOHOST_SETUP", 32))
	both32(v[80:], sectors)
	both16(v[120:], 1)
	both16(v[124:], 1)
	both16(v[128:], sector)
	both32(v[132:], tableSize)
	binary.LittleEndian.PutUint32(v[140:], littleTable)
	binary.BigEndian.PutUint32(v[148:], bigTable)
	copy(v[156:], record("\x00", root, sector, true))
	copy(v[190:], strings.Repeat(" ", 813-190))
	for _, date := range []int{813, 830, 847, 864} {
		copy(v[date:], strings.Repeat("0", 16))
	}
	v[881] = 1

	copy(at(end), "\xffCD001\x01")

	copy(at(littleTable), []byte{1, 0, root, 0, 0, 0, 1, 0, 0, 0})
	copy(at(bigTable), []byte{1, 0, 0, 0, 0, root, 0, 1, 0, 0})

	dir := at(root)
	for _, r := range [][]byte{
		record("\x00", root, sector, true),
		record("\x01", root, sector, true),
		record("AUTOUNATTEND.XML;1", file, len(answer), false),
	} {
		copy(dir, r)
		dir = dir[len(r):]
	}
	copy(at(file), answer)
	return image
}

func pad(s string, n int) string { return s + strings.Repeat(" ", n-len(s)) }

// ISO 9660 stores most numbers twice, in both byte orders.
func both32(b []byte, n int) {
	binary.LittleEndian.PutUint32(b, uint32(n))
	binary.BigEndian.PutUint32(b[4:], uint32(n))
}

func both16(b []byte, n int) {
	binary.LittleEndian.PutUint16(b, uint16(n))
	binary.BigEndian.PutUint16(b[2:], uint16(n))
}
