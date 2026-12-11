package secret

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func protect(plain []byte) ([]byte, string, error) {
	if len(plain) == 0 {
		return nil, "dpapi", nil
	}
	in := windows.DataBlob{Size: uint32(len(plain)), Data: &plain[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), "dpapi", nil
}

func unprotect(blob []byte, kind string) ([]byte, error) {
	switch kind {
	case "plain":
		return append([]byte(nil), blob...), nil
	case "dpapi":
	default:
		return nil, ErrUnreadable
	}
	if len(blob) == 0 {
		return nil, nil
	}
	in := windows.DataBlob{Size: uint32(len(blob)), Data: &blob[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, ErrUnreadable
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
