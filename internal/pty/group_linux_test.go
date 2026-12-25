package pty

import (
	"errors"
	"io"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func groupGone(t *testing.T, p *PTY) {
	t.Helper()
	group := p.cmd.Process.Pid
	for i := 0; i < 100; i++ {
		if err := unix.Kill(-group, 0); errors.Is(err, unix.ESRCH) {
			t.Logf("group gone after %d ms", i*20)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	out, _ := exec.Command("ps", "-o", "pid,ppid,pgid,sid,stat,cmd", "-g", strconv.Itoa(group)).CombinedOutput()
	t.Fatalf("processes of the terminal are still running:\n%s", out)
}

// ends fails the test unless do returns soon after the terminal closes.
func ends(t *testing.T, p *PTY, what string, do func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		do()
		close(done)
	}()
	time.Sleep(500 * time.Millisecond) // the program has started and do waits
	select {
	case <-done:
		t.Fatal(what, "did not wait")
	default:
	}
	p.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal(what, "goes on after the terminal closed")
	}
}

// A program that left the group keeps the terminal open, but not our end of it.
func TestCloseEndsReadingFromAProgramLeftBehind(t *testing.T) {
	t.Parallel()
	p, err := Start(command("setsid sleep 6 & sleep 300"), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	ends(t, p, "reading", func() { io.Copy(io.Discard, p) })
}

func TestCloseEndsWritingToAProgramThatDoesNotRead(t *testing.T) {
	t.Parallel()
	p, err := Start(command("stty raw -echo; sleep 300"), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	go io.Copy(io.Discard, p)
	ends(t, p, "writing", func() { p.Write(make([]byte, 1<<20)) })
}
