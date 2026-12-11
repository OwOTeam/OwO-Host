package ctl

import (
	"bytes"
	"io"
	"os/exec"
	"strings"
)

// Runner starts other programs. Tests replace it, so no test touches systemd or the Task Scheduler.
type Runner interface {
	// Output runs a program and returns what it printed, both streams together.
	Output(name string, args ...string) (string, error)
	// Attach runs a program with the terminal attached, for prompts and live logs.
	Attach(stdin io.Reader, stdout, stderr io.Writer, name string, args ...string) error
}

type execRunner struct{}

func (execRunner) Output(name string, args ...string) (string, error) {
	var buf bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	return strings.TrimSpace(buf.String()), err
}

func (execRunner) Attach(stdin io.Reader, stdout, stderr io.Writer, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}
