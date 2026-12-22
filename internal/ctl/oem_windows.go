package ctl

import (
	"golang.org/x/sys/windows"
)

// decodeOEM reads text in the console code page of this Windows installation.
func decodeOEM(raw []byte) string {
	const oemCodePage = 1 // CP_OEMCP
	if len(raw) == 0 {
		return ""
	}
	n, err := windows.MultiByteToWideChar(oemCodePage, 0, &raw[0], int32(len(raw)), nil, 0)
	if err != nil || n <= 0 {
		return string(raw)
	}
	wide := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(oemCodePage, 0, &raw[0], int32(len(raw)), &wide[0], n); err != nil {
		return string(raw)
	}
	return windows.UTF16ToString(wide)
}
