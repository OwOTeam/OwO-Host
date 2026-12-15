package devices

import (
	"encoding/binary"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getSystemFirmwareTable = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemFirmwareTable")

// firmwareTable asks Windows for the SMBIOS table; this needs no administrator rights.
func firmwareTable() ([]byte, error) {
	const rsmb = 'R'<<24 | 'S'<<16 | 'M'<<8 | 'B'
	size, _, err := getSystemFirmwareTable.Call(rsmb, 0, 0, 0)
	if size == 0 {
		return nil, err
	}
	buf := make([]byte, size)
	if n, _, err := getSystemFirmwareTable.Call(rsmb, 0, uintptr(unsafe.Pointer(&buf[0])), size); n == 0 {
		return nil, err
	}
	// RawSMBIOSData: four version bytes and the table's length come before the table.
	if len(buf) < 8 {
		return nil, errors.New("short SMBIOS data")
	}
	table := buf[8:]
	if length := int(binary.LittleEndian.Uint32(buf[4:])); length < len(table) {
		table = table[:length]
	}
	return table, nil
}

// dmiIDs has nothing to add on Windows: the table itself is always readable.
func dmiIDs() Firmware { return Firmware{} }
