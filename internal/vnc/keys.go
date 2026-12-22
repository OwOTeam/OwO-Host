package vnc

import (
	"encoding/binary"
	"io"
	"time"
)

// KeyX is the X11 number of the letter x.
const KeyX = 0x78

// PressKey signs in and presses one key every interval, count times. Other clients stay connected.
func PressKey(conn io.ReadWriter, secret string, key uint32, interval time.Duration, count int) error {
	if err := Login(conn, secret); err != nil {
		return err
	}
	if _, err := conn.Write([]byte{1}); err != nil { // ClientInit: share the screen
		return err
	}
	init := make([]byte, 24) // ServerInit up to the length of the desktop's name
	if _, err := io.ReadFull(conn, init); err != nil {
		return err
	}
	// The name, and anything the server sends later, is not needed.
	go io.Copy(io.Discard, conn)
	for range count {
		for _, down := range []byte{1, 0} {
			event := binary.BigEndian.AppendUint32([]byte{4, down, 0, 0}, key)
			if _, err := conn.Write(event); err != nil {
				return err
			}
		}
		time.Sleep(interval)
	}
	return nil
}
