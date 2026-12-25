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
	if os.Getenv("FAKE_SLOW") != "" {
		time.Sleep(300 * time.Millisecond)
		// A pipe would break, and end the tool, when the panel exits first.
		if out, err := os.Stdout.Stat(); err != nil || !out.Mode().IsRegular() {
			os.Exit(3)
		}
		fmt.Println("Total snapshots: 0")
		os.Exit(0)
	}
	guest, vmrun := os.Getenv("FAKE_VMCLI"), os.Getenv("FAKE_VMRUN")
	if guest == "" && vmrun == "" {
		os.Exit(m.Run())
	}
	// FAKE_CALLS names a file that collects what was asked of the stand-ins.
	if calls := os.Getenv("FAKE_CALLS"); calls != "" {
		note(calls, strings.Join(os.Args[1:], " "))
	}
	switch call := strings.Join(os.Args[1:], " "); call {
	case "-T ws checkToolsState /x/Lab.vmx":
		fmt.Println("vmware: a library warning")
		fmt.Println(vmrun)
		if vmrun != "running" {
			os.Exit(254) // as vmrun does for "unknown"
		}
	case "-T ws list":
		fmt.Printf("Total running VMs: 1\n%s\n", os.Getenv("FAKE_RUNNING"))
	case "-T ws reset /x/Lab.vmx soft", "/x/Lab.vmx ConfigParams SetEntry tools.remindInstall TRUE":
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

func note(file, line string) {
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(4)
	}
	fmt.Fprintln(f, line)
	f.Close()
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
	discLimit, discGuess = 6*time.Second, 2*time.Second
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

// Work on a whole disk is never cut off, however long it takes.
func TestDiskWorkHasNoTimeLimit(t *testing.T) {
	limit := toolTimeout
	defer func() { toolTimeout = limit }()
	c := standIn(t, "vmrun", "vdisk")
	c.VDiskManager = strings.Replace(c.VMRun, "vmrun", "vdisk", 1)
	t.Setenv("FAKE_SLOW", "1")
	ctx := context.Background()
	if _, code := c.Snapshots(ctx, "/x/Lab.vmx"); code != "" {
		t.Fatal("the output is read back from the file:", code)
	}
	toolTimeout = 50 * time.Millisecond
	for name, code := range map[string]string{
		"defragment": c.Defragment(ctx, "/x/Lab.vmdk"), "shrink": c.Shrink(ctx, "/x/Lab.vmdk"),
		"grow": c.GrowDisk(ctx, "/x/Lab.vmdk", 40), "clone": c.Clone(ctx, "/x/Lab.vmx", "/x/Copy.vmx", false, "", "Copy"),
	} {
		if code != "" {
			t.Errorf("%s: %s", name, code)
		}
	}
	if code := c.CreateDisk(ctx, "/x/New.vmdk", 1); code == "" {
		t.Error("the limit of the others did not apply, so this test proves nothing")
	}
}
