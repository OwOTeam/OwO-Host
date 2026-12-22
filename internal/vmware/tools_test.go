package vmware

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The test program itself stands in for vmcli and vmrun: FAKE_VMCLI says what the guest can do,
// FAKE_VMRUN how vmrun behaves.
func TestMain(m *testing.M) {
	guest, vmrun := os.Getenv("FAKE_VMCLI"), os.Getenv("FAKE_VMRUN")
	if guest == "" && vmrun == "" {
		os.Exit(m.Run())
	}
	switch call := strings.Join(os.Args[1:], " "); call {
	case "/x/Lab.vmx MKS SetGuestResolution 1280 720":
		if guest != "ready" {
			os.Exit(127)
		}
	case "/x/Lab.vmx Tools Query":
		fmt.Printf("GuestCaps:\n  resolutionSet: %t\ninstaller:\n  installStatus: %s\n", guest == "refuses", guest)
	case "-T ws installTools /x/Lab.vmx":
		if vmrun == "waits" {
			time.Sleep(time.Minute)
		}
		if vmrun == "fails" {
			fmt.Println("Error: no Tools image")
			os.Exit(255)
		}
	default:
		fmt.Fprintln(os.Stderr, "unexpected call", call)
		os.Exit(2)
	}
	os.Exit(0)
}

// standIn puts copies of the test program where Workstation's programs would be.
func standIn(t *testing.T, names ...string) *Client {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir, suffix := t.TempDir(), ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name+suffix), program, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return &Client{VMRun: filepath.Join(dir, "vmrun"+suffix)}
}

func TestSetScreen(t *testing.T) {
	if code := standIn(t).SetScreen(context.Background(), "/x/Lab.vmx", 1280, 720); code != "unsupported" {
		t.Fatal("without vmcli:", code)
	}
	c := standIn(t, "vmcli")
	for guest, want := range map[string]string{"ready": "", "bare": "noTools", "refuses": "screenFailed"} {
		t.Setenv("FAKE_VMCLI", guest)
		if code := c.SetScreen(context.Background(), "/x/Lab.vmx", 1280, 720); code != want {
			t.Errorf("%s guest: %q, want %q", guest, code, want)
		}
	}
}

func TestInstallToolsReturnsOnceTheDiscIsIn(t *testing.T) {
	limit, guess := discLimit, discGuess
	discLimit, discGuess = 3*time.Second, 2*time.Second
	defer func() { discLimit, discGuess = limit, guess }()
	both, old := standIn(t, "vmrun", "vmcli"), standIn(t, "vmrun")
	for _, tc := range []struct {
		name         string
		c            *Client
		vmrun, guest string
		want         string
	}{
		{"the disc is in while vmrun waits", both, "waits", "inserted", ""},
		{"the disc never gets in", both, "waits", "idle", "upstreamError"},
		{"vmrun fails", both, "fails", "idle", "upstreamError"},
		{"vmrun ends by itself", both, "ends", "idle", ""},
		{"no vmcli, vmrun waits", old, "waits", "", ""},
		{"no vmcli, vmrun fails", old, "fails", "", "upstreamError"},
		{"no vmrun", &Client{}, "", "", "unsupported"},
	} {
		t.Setenv("FAKE_VMRUN", tc.vmrun)
		t.Setenv("FAKE_VMCLI", tc.guest)
		started := time.Now()
		if code := tc.c.InstallTools(context.Background(), "/x/Lab.vmx"); code != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, code, tc.want)
		}
		if time.Since(started) > 10*time.Second {
			t.Errorf("%s: it waited for vmrun", tc.name)
		}
	}
}
