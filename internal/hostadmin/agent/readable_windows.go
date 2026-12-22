package agent

import (
	"unicode/utf8"

	"golang.org/x/sys/windows"
)

// oemCodePage stands for the system's console code page, 936 on a Chinese Windows.
const oemCodePage = 1

// readable is a program's output as text. Windows' own programs write in the console's code page,
// not in UTF-8.
func readable(out string) string {
	if out == "" || utf8.ValidString(out) {
		return out
	}
	raw := []byte(out)
	n, err := windows.MultiByteToWideChar(oemCodePage, 0, &raw[0], int32(len(raw)), nil, 0)
	if err != nil || n == 0 {
		return out
	}
	wide := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(oemCodePage, 0, &raw[0], int32(len(raw)), &wide[0], n); err != nil {
		return out
	}
	return windows.UTF16ToString(wide)
}
