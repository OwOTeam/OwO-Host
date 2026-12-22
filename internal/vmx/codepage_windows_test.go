package vmx

import "testing"

// The conversion Windows does, on a real one.
func TestWindowsConvertsItsCodePages(t *testing.T) {
	f := Parse(".encoding = \"GBK\"\ndisplayName = \"\xc9\xfa\xb2\xfa\"\n")
	if name, _ := f.Get("displayName"); name != "生产" {
		t.Fatalf("%q", name)
	}
	if err := f.Set("displayName", "测试"); err != nil || f.lines[1] != "displayName = \"\xb2\xe2\xca\xd4\"" {
		t.Fatalf("%q %v", f.lines, err)
	}
	if err := f.Set("displayName", "한국어 😀"); err != ErrEncoding {
		t.Fatal("GBK has no such characters", err)
	}
}
