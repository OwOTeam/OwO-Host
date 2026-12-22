package vmx

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll") // a known DLL: always the system's own
	multiByteToWideChar = kernel32.NewProc("MultiByteToWideChar")
	wideCharToMultiByte = kernel32.NewProc("WideCharToMultiByte")
)

const errInvalidChars = 8 // MB_ERR_INVALID_CHARS

// fromPage and toPage let Windows convert, so every page it knows works without tables of our own.
var fromPage = func(raw string, page int) (string, bool) {
	in := []byte(raw)
	if len(in) == 0 {
		return "", true
	}
	n, _, _ := multiByteToWideChar.Call(uintptr(page), errInvalidChars, uintptr(unsafe.Pointer(&in[0])), uintptr(len(in)), 0, 0)
	if n == 0 {
		return "", false
	}
	out := make([]uint16, n)
	n, _, _ = multiByteToWideChar.Call(uintptr(page), errInvalidChars, uintptr(unsafe.Pointer(&in[0])), uintptr(len(in)), uintptr(unsafe.Pointer(&out[0])), n)
	return string(utf16.Decode(out[:n])), n > 0
}

var toPage = func(text string, page int) (string, bool) {
	in := utf16.Encode([]rune(text))
	if len(in) == 0 {
		return "", true
	}
	n, _, _ := wideCharToMultiByte.Call(uintptr(page), 0, uintptr(unsafe.Pointer(&in[0])), uintptr(len(in)), 0, 0, 0, 0)
	if n == 0 {
		return "", false
	}
	out := make([]byte, n)
	n, _, _ = wideCharToMultiByte.Call(uintptr(page), 0, uintptr(unsafe.Pointer(&in[0])), uintptr(len(in)), uintptr(unsafe.Pointer(&out[0])), n, 0, 0)
	return string(out[:n]), n > 0
}
