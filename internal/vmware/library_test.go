package vmware

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnregisterDropsOnlyThatEntry(t *testing.T) {
	dir := t.TempDir()
	library := filepath.Join(dir, "inventory.vmls")
	keep := "/srv/vms/keep/keep.vmx"
	drop := "/srv/vms/drop/drop.vmx"
	original := ".encoding = \"UTF-8\"\r\n" +
		"vmlist1.config = \"" + keep + "\"\r\n" +
		"vmlist1.DisplayName = \"keep\"\r\n" +
		"vmlist2.config = \"" + drop + "\"\r\n" +
		"vmlist2.DisplayName = \"drop\"\r\n" +
		"vmlist20.config = \"/srv/vms/other.vmx\"\r\n" +
		"index.count = \"1\"\r\n"
	os.WriteFile(library, []byte(original), 0o600)
	if code := unregister(library, drop); code != "" {
		t.Fatal(code)
	}
	data, _ := os.ReadFile(library)
	got := string(data)
	if strings.Contains(got, "drop") || !strings.Contains(got, keep) || !strings.Contains(got, "vmlist20.config") || !strings.Contains(got, "index.count") {
		t.Fatalf("only vmlist2 should go:\n%s", got)
	}
	if backup, _ := os.ReadFile(library + ".owovm.bak"); string(backup) != original {
		t.Fatal("the previous file is kept")
	}
	if code := unregister(library, drop); code != "notFound" {
		t.Fatal(code)
	}
}

// Chinese Windows writes the file in GBK. ASCII paths still match; others are refused, not guessed.
func TestUnregisterInALocalCodePage(t *testing.T) {
	library := filepath.Join(t.TempDir(), "inventory.vmls")
	gbk := []byte(".encoding = \"GBK\"\nvmlist1.config = \"D:\\VMs\\\xd6\xd0\\a.vmx\"\nvmlist2.config = \"D:\\VMs\\b\\b.vmx\"\n")
	os.WriteFile(library, gbk, 0o600)
	if code := unregister(library, `D:\VMs\中\a.vmx`); code != "unsupportedPath" {
		t.Fatal(code)
	}
	if code := unregister(library, `D:\VMs\b\b.vmx`); code != "" {
		t.Fatal(code)
	}
	data, _ := os.ReadFile(library)
	if !strings.Contains(string(data), "\xd6\xd0") || strings.Contains(string(data), "b.vmx") {
		t.Fatalf("bytes of other entries must stay as they were: %q", data)
	}
}
