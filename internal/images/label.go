package images

import (
	"io"
	"os"
	"strings"
)

// Label reads the volume label of an ISO 9660 image: 32 characters at byte 40 of the primary volume
// descriptor in sector 16. Images whose main file system is UDF, such as Windows installers, keep
// one there too. It returns "" when there is none.
func Label(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sector := make([]byte, 2048)
	// Volume descriptors follow one another from sector 16 until the terminator (type 255).
	for n := int64(16); n < 32; n++ {
		if _, err := f.ReadAt(sector, n*2048); err != nil && err != io.EOF {
			return ""
		}
		if string(sector[1:6]) != "CD001" || sector[0] == 255 {
			return ""
		}
		if sector[0] == 1 {
			return strings.TrimSpace(strings.TrimRight(string(sector[40:72]), "\x00"))
		}
	}
	return ""
}
