package pty

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// PTY is a running program and the controller side of its terminal.
type PTY struct {
	tty  *os.File
	cmd  *exec.Cmd
	done chan struct{}
	once sync.Once
}

// Start runs c in its own session and process group, so it and everything it starts can be ended
// together; the panel's service unit uses KillMode=process and would leave them running.
func Start(c Command, cols, rows int) (*PTY, error) {
	controller, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	var n uint32
	err = control(controller, func(fd int) error {
		if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
			return err
		}
		n, err = unix.IoctlGetUint32(fd, unix.TIOCGPTN)
		return err
	})
	if err != nil {
		controller.Close()
		return nil, err
	}
	terminal, err := os.OpenFile("/dev/pts/"+strconv.Itoa(int(n)), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		controller.Close()
		return nil, err
	}
	defer terminal.Close() // the child keeps its own copy
	p := &PTY{tty: controller, done: make(chan struct{})}
	if err := p.Resize(cols, rows); err != nil {
		controller.Close()
		return nil, err
	}
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Dir, cmd.Env = c.Dir, c.Env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = terminal, terminal, terminal
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		controller.Close()
		return nil, err
	}
	p.cmd = cmd
	go func() {
		cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

// Read returns the program's output. It ends with io.EOF once the program has exited.
func (p *PTY) Read(b []byte) (int, error) {
	n, err := p.tty.Read(b)
	if errors.Is(err, syscall.EIO) {
		// Linux reports EIO when the last program using the terminal has gone.
		return n, io.EOF
	}
	return n, err
}

func (p *PTY) Write(b []byte) (int, error) { return p.tty.Write(b) }

func (p *PTY) Resize(cols, rows int) error {
	cols, rows = clamp(cols, rows)
	return control(p.tty, func(fd int) error {
		return unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Col: uint16(cols), Row: uint16(rows)})
	})
}

// Close hangs up like a closed terminal window, then ends the whole process group if it lingers.
func (p *PTY) Close() error {
	p.once.Do(func() {
		if p.cmd != nil {
			group := -p.cmd.Process.Pid
			unix.Kill(group, unix.SIGHUP)
			select {
			case <-p.done:
			case <-time.After(2 * time.Second):
			}
			unix.Kill(group, unix.SIGKILL)
		}
		p.tty.Close()
	})
	return nil
}

// control runs do with the file's descriptor. Unlike Fd, this leaves the file non-blocking, so Close
// ends a Read or Write that waits, even while a program that left the group keeps the terminal open.
func control(f *os.File, do func(fd int) error) error {
	raw, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var inner error
	if err := raw.Control(func(fd uintptr) { inner = do(int(fd)) }); err != nil {
		return err
	}
	return inner
}
