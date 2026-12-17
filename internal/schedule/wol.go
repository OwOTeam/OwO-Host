package schedule

import (
	"bytes"
	"net"
)

// ParseMAC accepts a 48-bit address such as aa:bb:cc:dd:ee:ff.
func ParseMAC(s string) (net.HardwareAddr, error) {
	mac, err := net.ParseMAC(s)
	if err == nil && len(mac) != 6 {
		err = &net.AddrError{Err: "not a 48-bit address", Addr: s}
	}
	return mac, err
}

// MagicPacket is six 0xFF bytes and the address sixteen times.
func MagicPacket(mac net.HardwareAddr) []byte {
	return append(bytes.Repeat([]byte{0xFF}, 6), bytes.Repeat(mac, 16)...)
}

// Wake sends the magic packet to the local broadcast address on UDP port 9.
func Wake(mac string) error {
	addr, err := ParseMAC(mac)
	if err != nil {
		return err
	}
	conn, err := net.Dial("udp4", "255.255.255.255:9")
	if err != nil {
		return err
	}
	defer conn.Close()
	_, err = conn.Write(MagicPacket(addr))
	return err
}
