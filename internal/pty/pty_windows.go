package pty

import (
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PTY is a running program attached to a Windows pseudo console.
type PTY struct {
	console windows.Handle
	process windows.Handle
	job     windows.Handle
	in      *os.File // what we write: the program's input
	out     *os.File // what we read: the console's rendering, as VT sequences
	once    sync.Once
	hangup  sync.Once
}

// Start runs c on a new pseudo console. The program and everything it starts are in a job object
// that ends them all when the terminal closes.
func Start(c Command, cols, rows int) (*PTY, error) {
	var inRead, inWrite, outRead, outWrite windows.Handle
	if err := windows.CreatePipe(&inRead, &inWrite, nil, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		windows.CloseHandle(inRead)
		windows.CloseHandle(inWrite)
		return nil, err
	}
	p := &PTY{in: os.NewFile(uintptr(inWrite), "pty-in"), out: os.NewFile(uintptr(outRead), "pty-out")}
	cols, rows = clamp(cols, rows)
	err := windows.CreatePseudoConsole(windows.Coord{X: int16(cols), Y: int16(rows)}, inRead, outWrite, 0, &p.console)
	// The console holds its own copies of these two ends.
	windows.CloseHandle(inRead)
	windows.CloseHandle(outWrite)
	if err != nil {
		p.in.Close()
		p.out.Close()
		return nil, err
	}
	if err := p.spawn(c); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

func (p *PTY) spawn(c Command) error {
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return err
	}
	defer attrs.Delete()
	// The attribute's value is the console handle itself, not a pointer to it.
	console := *(*unsafe.Pointer)(unsafe.Pointer(&p.console))
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, console, unsafe.Sizeof(p.console)); err != nil {
		return err
	}
	info := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	info.Cb = uint32(unsafe.Sizeof(info))
	// Empty standard handles: otherwise a panel whose output is redirected hands its own to the
	// program, which then writes there instead of to the pseudo console.
	info.Flags = windows.STARTF_USESTDHANDLES
	line := windows.ComposeCommandLine(append([]string{c.Path}, c.Args...))
	commandLine, err := windows.UTF16PtrFromString(line)
	if err != nil {
		return err
	}
	application, err := windows.UTF16PtrFromString(c.Path)
	if err != nil {
		return err
	}
	var dir *uint16
	if c.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(c.Dir); err != nil {
			return err
		}
	}
	env, err := environmentBlock(c.Env)
	if err != nil {
		return err
	}
	if p.job, err = windows.CreateJobObject(nil, nil); err != nil {
		return err
	}
	limit := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limit.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(p.job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limit)), uint32(unsafe.Sizeof(limit))); err != nil {
		return err
	}
	var process windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	if err := windows.CreateProcess(application, commandLine, nil, nil, false, flags, env, dir, &info.StartupInfo, &process); err != nil {
		return err
	}
	// Join the job before the program runs, so nothing it starts can slip out.
	if err := windows.AssignProcessToJobObject(p.job, process.Process); err != nil {
		windows.TerminateProcess(process.Process, 1)
		windows.CloseHandle(process.Thread)
		windows.CloseHandle(process.Process)
		return err
	}
	windows.ResumeThread(process.Thread)
	windows.CloseHandle(process.Thread)
	p.process = process.Process
	go func() {
		// The pipe stays open after the program exits; closing the console ends it once Read has
		// taken what the program still printed. Close releases the rest.
		windows.WaitForSingleObject(p.process, windows.INFINITE)
		p.closeConsole()
	}()
	return nil
}

// environmentBlock is the double-NUL-terminated list CreateProcess expects.
func environmentBlock(env []string) (*uint16, error) {
	var b strings.Builder
	for _, kv := range env {
		if strings.ContainsRune(kv, 0) {
			return nil, errors.New("environment contains NUL")
		}
		b.WriteString(kv)
		b.WriteByte(0)
	}
	b.WriteByte(0)
	block := utf16.Encode([]rune(b.String())) // keeps the NULs, unlike syscall.StringToUTF16
	return &block[0], nil
}

// Read returns what the console draws. It ends with io.EOF once the program has exited.
func (p *PTY) Read(b []byte) (int, error) {
	n, err := p.out.Read(b)
	if err != nil && (errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, os.ErrClosed)) {
		return n, io.EOF
	}
	return n, err
}

func (p *PTY) Write(b []byte) (int, error) { return p.in.Write(b) }

func (p *PTY) Resize(cols, rows int) error {
	cols, rows = clamp(cols, rows)
	return windows.ResizePseudoConsole(p.console, windows.Coord{X: int16(cols), Y: int16(rows)})
}

// Close ends the program and everything it started, then the console.
func (p *PTY) Close() error {
	p.once.Do(func() {
		if p.job != 0 {
			windows.CloseHandle(p.job) // KILL_ON_JOB_CLOSE ends the whole tree
		}
		if p.process != 0 {
			windows.TerminateProcess(p.process, 1)
			windows.CloseHandle(p.process)
		}
		// The output goes first, so closing the console cannot wait for someone to read it.
		p.in.Close()
		p.out.Close()
		p.closeConsole()
	})
	return nil
}

func (p *PTY) closeConsole() {
	p.hangup.Do(func() {
		if p.console != 0 {
			windows.ClosePseudoConsole(p.console)
		}
	})
}
