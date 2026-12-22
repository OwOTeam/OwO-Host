package vmx

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ErrEncoding means a value cannot be written in the file's own encoding, or that the panel does not
// know that encoding.
var ErrEncoding = errors.New("the .vmx file's text encoding is not supported")

// Windows code pages. A .vmx names its encoding in the ".encoding" line; Workstation on Windows
// writes the system's one there.
const (
	pageUnknown = -1
	pageSystem  = 0 // what the system uses, for a file that names none
	pageUTF8    = 65001
)

// pages holds the names VMware uses besides "windows-125x". ASCII characters are the same single
// byte in every one of them, so lines without other characters can be edited as they are.
var pages = map[string]int{
	"utf-8": pageUTF8, "us-ascii": 20127,
	"gbk": 936, "gb2312": 936, "gb18030": 54936, "big5": 950, "big5-hkscs": 950,
	"shift-jis": 932, "shift_jis": 932, "euc-jp": 20932, "euc-kr": 51949,
	"iso-8859-1": 28591, "iso-8859-2": 28592, "iso-8859-5": 28595, "iso-8859-7": 28597, "iso-8859-9": 28599, "iso-8859-15": 28605,
}

// windowsPages are the ones that also go by "windows-N" and "cpN".
var windowsPages = map[int]bool{874: true, 932: true, 936: true, 949: true, 950: true,
	1250: true, 1251: true, 1252: true, 1253: true, 1254: true, 1255: true, 1256: true, 1257: true, 1258: true}

func pageOf(name string) int {
	name = strings.ToLower(strings.TrimSpace(name))
	if page, ok := pages[name]; ok {
		return page
	}
	number := strings.TrimPrefix(strings.TrimPrefix(name, "windows-"), "cp")
	if n, err := strconv.Atoi(number); err == nil && number != name && windowsPages[n] {
		return n
	}
	return pageUnknown
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// decode turns bytes of a code page into text. What cannot be read shows as U+FFFD.
func decode(raw string, page int) string {
	if isASCII(raw) {
		return raw
	}
	if page != pageUTF8 && page != pageUnknown {
		if text, ok := fromPage(raw, page); ok {
			return text
		}
	}
	return strings.ToValidUTF8(raw, "\uFFFD")
}

// encode is the reverse; ok is false when the page lacks a character or cannot be written here.
func encode(text string, page int) (raw string, ok bool) {
	if isASCII(text) || page == pageUTF8 {
		return text, page != pageUnknown
	}
	raw, ok = toPage(text, page)
	if !ok {
		return "", false
	}
	// Windows puts "?" or a similar letter where the page has none.
	back, ok := fromPage(raw, page)
	return raw, ok && back == text
}
