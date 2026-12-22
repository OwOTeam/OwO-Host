package ctl

import (
	"bytes"
	"io"
	"os/exec"
	"strings"
	"unicode/utf8"
)

// Runner starts other programs. Tests replace it, so no test touches systemd or the Task Scheduler.
type Runner interface {
	// Output runs a program and returns what it printed, both streams together.
	Output(name string, args ...string) (string, error)
	// Attach runs a program with the terminal attached, for prompts and live logs.
	Attach(stdin io.Reader, stdout, stderr io.Writer, name string, args ...string) error
}

// systemText reads what a program printed. schtasks and sc.exe write in the console code page of the
// Windows language, for example 936 on Chinese Windows, unless it happens to be UTF-8.
func systemText(raw []byte, decode func([]byte) string) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	return decode(raw)
}

type execRunner struct{}

func (execRunner) Output(name string, args ...string) (string, error) {
	var buf bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	return strings.TrimSpace(systemText(buf.Bytes(), decodeOEM)), err
}

func (execRunner) Attach(stdin io.Reader, stdout, stderr io.Writer, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}
