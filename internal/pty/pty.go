// Package pty runs a program on a pseudo terminal: a Linux /dev/ptmx pair or a Windows ConPTY.
// The program sees a real terminal, so it prints colours and redraws the screen as usual.
package pty

import "errors"

// ErrUnsupported is returned on systems without a pseudo terminal this package knows.
var ErrUnsupported = errors.New("pseudo terminals are not supported on this system")

// Command is what to run.
type Command struct {
	Path string   // absolute path of the program
	Args []string // arguments after the program name
	Dir  string   // working directory; empty keeps the panel's
	Env  []string // the whole environment, KEY=value
}

func clamp(cols, rows int) (int, int) {
	return min(max(cols, 2), 1000), min(max(rows, 1), 500)
}
