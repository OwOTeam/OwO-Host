//go:build linux || windows

package pty

import (
	"bytes"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// readAll collects output until the program exits or the time runs out.
func readAll(t *testing.T, p *PTY, limit time.Duration) string {
	t.Helper()
	var out bytes.Buffer
	done := make(chan struct{})
	go func() {
		io.Copy(&out, p)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
		p.Close()
		<-done
		t.Fatalf("no end of output after %v:\n%q", limit, out.String())
	}
	return out.String()
}

func command(script string) Command {
	if runtime.GOOS == "windows" {
		ps := os.Getenv("SystemRoot") + `\System32\WindowsPowerShell\v1.0\powershell.exe`
		return Command{Path: ps, Args: []string{"-NoProfile", "-NonInteractive", "-Command", script}, Env: os.Environ()}
	}
	return Command{Path: "/bin/sh", Args: []string{"-c", script}, Env: append(os.Environ(), "TERM=xterm-256color")}
}

// Colours come through as ANSI sequences, and the program sees the size it was given.
func TestColoursAndSize(t *testing.T) {
	script := `printf '\033[31mred\033[0m\n'; stty size`
	if runtime.GOOS == "windows" {
		script = `Write-Host -ForegroundColor Red red; [Console]::WindowWidth; [Console]::WindowHeight`
	}
	p, err := Start(command(script), 123, 45)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	out := readAll(t, p, 20*time.Second)
	if !strings.Contains(out, "\x1b[") || !strings.Contains(out, "red") {
		t.Fatalf("no coloured output: %q", out)
	}
	if !strings.Contains(out, "123") || !strings.Contains(out, "45") {
		t.Fatalf("the program did not see 123 columns and 45 rows: %q", out)
	}
}

// Closing ends the program and whatever it started.
func TestCloseEndsEverything(t *testing.T) {
	script := `sleep 300 & sleep 300`
	if runtime.GOOS == "windows" {
		script = `Start-Process -NoNewWindow ping -ArgumentList '-n','300','127.0.0.1'; Start-Sleep 300`
	}
	p, err := Start(command(script), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	began := time.Now()
	p.Close()
	readAll(t, p, 10*time.Second)
	if time.Since(began) > 8*time.Second {
		t.Fatal("closing took too long")
	}
	groupGone(t, p)
}
