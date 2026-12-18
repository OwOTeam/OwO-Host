package i18n

import "syscall"

// systemTag maps the Windows display language to a tag; only the base language matters to Match.
func systemTag() string {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")
	if proc.Find() != nil {
		return ""
	}
	id, _, _ := proc.Call()
	switch id & 0x3ff { // the primary language part of a LANGID
	case 0x04:
		return "zh-CN"
	case 0x09:
		return "en"
	}
	return ""
}
