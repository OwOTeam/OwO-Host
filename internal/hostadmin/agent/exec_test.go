//go:build linux

package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// runuser forks: ending only the direct child leaves its cat behind, holding the output open.
func TestATimeoutEndsTheWholeProgram(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	out, err := Exec{}.Run(ctx, "", "sh", "-c", `cat "$1" & echo $!; wait`, "sh", pipe)
	if err == nil || time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	// The child is gone too. It may linger as a zombie until init takes it.
	pid := strings.TrimSpace(out)
	for i := 0; ; i++ {
		stat, err := os.ReadFile("/proc/" + pid + "/stat")
		if err != nil || strings.Contains(string(stat), ") Z ") {
			break
		}
		if i > 50 {
			t.Fatalf("still running: %s", stat)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAProgramThatLeavesAnotherBehindStillSucceeded(t *testing.T) {
	out, err := Exec{}.Run(t.Context(), "", "sh", "-c", "sleep 5 & echo done")
	if err != nil || out != "done\n" {
		t.Fatalf("%q %v", out, err)
	}
}

func TestOutputIsCapped(t *testing.T) {
	out, err := Exec{}.Run(t.Context(), "", "head", "-c", "70M", "/dev/zero")
	if !errors.Is(err, errOutput) || len(out) != maxOutput {
		t.Fatalf("%d bytes, %v", len(out), err)
	}
	// The largest real answer, 20,000 log entries, passes whole.
	if out, err := (Exec{}).Run(t.Context(), "", "head", "-c", "30M", "/dev/zero"); err != nil || len(out) != 30<<20 {
		t.Fatalf("%d bytes, %v", len(out), err)
	}
}

// An ordinary user decides what lies in their home: an endless file or a pipe must neither fill the
// memory nor keep the helper waiting.
func TestKeysFilesThatAreNotFiles(t *testing.T) {
	a, f, p := newAgent(t)
	home := t.TempDir()
	a.Run = &asSelf{fake: f}
	os.WriteFile(p.Passwd, []byte("vmowner:x:1000:1000::"+home+":/bin/bash\n"), 0o644)
	os.WriteFile(p.Group, []byte("vmowner:x:1000:\n"), 0o644)
	os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
	keys := filepath.Join(home, ".ssh", "authorized_keys")
	path := "/v1/accounts/users/vmowner/keys"
	start := time.Now()

	os.Symlink("/dev/zero", keys)
	if _, answer := call(t, a, "GET", path, ""); answer["error"] != "keysTooLarge" {
		t.Fatalf("%.80v", answer)
	}
	os.Remove(keys)
	syscall.Mkfifo(keys, 0o600)
	call(t, a, "GET", path, "")
	os.Remove(keys)
	if code, answer := call(t, a, "GET", path, ""); code != 200 || answer["text"] != "" {
		t.Fatalf("a missing file is no keys: %d %v", code, answer)
	}
	syscall.Mkfifo(keys+".owohost-new", 0o600)
	if code, answer := call(t, a, "PUT", path, `{"keys":"# mine"}`); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	if code, answer := call(t, a, "GET", path, ""); code != 200 || answer["text"] != "# mine\n" {
		t.Fatalf("%d %v", code, answer)
	}
	if info, _ := os.Stat(keys); info == nil || info.Mode() != 0o600 {
		t.Fatalf("%v", info)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %v", took)
	}
}
