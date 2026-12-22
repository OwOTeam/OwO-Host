package vmware

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The test program itself stands in for vmcli: FAKE_VMCLI says what the guest can do.
func TestMain(m *testing.M) {
	guest := os.Getenv("FAKE_VMCLI")
	if guest == "" {
		os.Exit(m.Run())
	}
	switch call := strings.Join(os.Args[1:], " "); call {
	case "/x/Lab.vmx MKS SetGuestResolution 1280 720":
		if guest != "ready" {
			os.Exit(127)
		}
	case "/x/Lab.vmx Tools Query":
		fmt.Printf("GuestCaps:\n  resolutionSet: %t\n", guest == "refuses")
	default:
		fmt.Fprintln(os.Stderr, "unexpected call", call)
		os.Exit(2)
	}
	os.Exit(0)
}

func TestSetScreen(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, suffix := t.TempDir(), ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	c := &Client{VMRun: filepath.Join(dir, "vmrun"+suffix)}
	if code := c.SetScreen(context.Background(), "/x/Lab.vmx", 1280, 720); code != "unsupported" {
		t.Fatal("without vmcli:", code)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "vmcli"+suffix), program, 0o700); err != nil {
		t.Fatal(err)
	}
	for guest, want := range map[string]string{"ready": "", "bare": "noTools", "refuses": "screenFailed"} {
		t.Setenv("FAKE_VMCLI", guest)
		if code := c.SetScreen(context.Background(), "/x/Lab.vmx", 1280, 720); code != want {
			t.Errorf("%s guest: %q, want %q", guest, code, want)
		}
	}
}
