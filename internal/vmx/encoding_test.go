package vmx

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// fakePages stands in for the conversion Windows does: 生产 and 测试 in GBK.
func fakePages(t *testing.T) {
	from, to := fromPage, toPage
	t.Cleanup(func() { fromPage, toPage = from, to })
	pairs := []string{"\xc9\xfa\xb2\xfa", "生产", "\xb2\xe2\xca\xd4", "测试"}
	fromPage = func(raw string, page int) (string, bool) {
		text := strings.NewReplacer(pairs...).Replace(raw)
		return text, page == 936 && !strings.Contains(text, "\xc9")
	}
	toPage = func(text string, page int) (string, bool) {
		var back []string
		for i := 0; i < len(pairs); i += 2 {
			back = append(back, pairs[i+1], pairs[i])
		}
		return strings.NewReplacer(append(back, "한", "?")...).Replace(text), page == 936
	}
}

const gbk = ".encoding = \"GBK\"\ndisplayName = \"\xc9\xfa\xb2\xfa\"\nmemsize = \"1024\"\n"

func TestValuesFollowTheFilesEncoding(t *testing.T) {
	fakePages(t)
	f := Parse(gbk)
	if name, _ := f.Get("displayName"); name != "生产" {
		t.Fatalf("read %q", name)
	}
	if err := f.SetMemory(2048); err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(gbk, "1024", "2048", 1); f.String() != want {
		t.Fatalf("the other lines changed:\n%q", f.String())
	}
	if err := f.Set("displayName", "测试"); err != nil || !strings.Contains(f.String(), "displayName = \"\xb2\xe2\xca\xd4\"") {
		t.Fatalf("written %q %v", f.String(), err)
	}
	if err := f.Set("displayName", "한"); !errors.Is(err, ErrEncoding) {
		t.Fatal("a character the encoding lacks must be refused, not replaced:", err)
	}
}

// Without the conversion, such as on Linux, plain ASCII edits are still safe.
func TestAKnownEncodingWithoutConversion(t *testing.T) {
	from, to := fromPage, toPage
	t.Cleanup(func() { fromPage, toPage = from, to })
	fromPage = func(string, int) (string, bool) { return "", false }
	toPage = fromPage
	f := Parse(gbk)
	if name, _ := f.Get("displayName"); !strings.Contains(name, "\uFFFD") {
		t.Fatalf("%q", name)
	}
	if !f.Editable() || f.SetMemory(2048) != nil || !strings.Contains(f.String(), "\xc9\xfa\xb2\xfa") {
		t.Fatalf("%q", f.String())
	}
	if err := f.Set("displayName", "生产"); !errors.Is(err, ErrEncoding) {
		t.Fatal("UTF-8 must not get into a GBK file:", err)
	}
}

func TestWhichEncodingsAreKnown(t *testing.T) {
	for name, editable := range map[string]bool{"UTF-8": true, "GBK": true, "windows-1252": true, "Shift_JIS": true, "cp950": true,
		"UTF-16LE": false, "windows-12": false, "1252": false, "": false} {
		if f := Parse(".encoding = \"" + name + "\"\n"); f.Editable() != editable {
			t.Errorf("%q: editable %v", name, f.Editable())
		}
	}
	if f := Parse("memsize = \"4\"\n"); !f.Editable() || f.Set("displayName", "生产") != nil {
		t.Error("a file that names no encoding is UTF-8")
	}
}

func TestSnapshotFileAndDiskParent(t *testing.T) {
	list := Parse(`.encoding = "UTF-8"
snapshot.lastUID = "2"
snapshot0.uid = "1"
snapshot0.displayName = "base"
snapshot0.disk0.fileName = "Lab.vmdk"
snapshot0.disk0.node = "nvme0:0"
snapshot0.clone0 = "/vms/B/B.vmx"
snapshot0.clone1 = "/vms/C/C.vmx"
snapshot0.numClones = "2"
snapshot1.displayName = "later"
snapshot1.disk0.fileName = "Lab-000001.vmdk"
snapshot.numSnapshots = "2"
`).Snapshots()
	if len(list) != 2 || list[0].Name != "base" || !slices.Equal(list[0].Disks, []string{"Lab.vmdk"}) ||
		!slices.Equal(list[0].Clones, []string{"/vms/B/B.vmx", "/vms/C/C.vmx"}) || list[1].Name != "later" || list[1].Clones != nil {
		t.Fatalf("%+v", list)
	}
	head := "KDMV\x00\x00# Disk DescriptorFile\nversion=1\nencoding=\"UTF-8\"\nCID=1\nparentCID=2\ncreateType=\"monolithicSparse\"\nparentFileNameHint=\"/vms/Lab/Lab.vmdk\"\n"
	if got := DiskParent([]byte(head)); got != "/vms/Lab/Lab.vmdk" {
		t.Fatalf("%q", got)
	}
	if got := DiskParent([]byte("parentCID=ffffffff\n")); got != "" {
		t.Fatalf("%q", got)
	}
}
