package ctl

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func NewService() Service { return NewServiceAt("") }

// NewServiceAt manages the installation under root; empty means the user's profile.
func NewServiceAt(root string) Service {
	self, _ := os.Executable()
	current, _ := user.Current()
	name := os.Getenv("USERDOMAIN") + `\` + os.Getenv("USERNAME")
	if current != nil {
		name = current.Username
	}
	if root == "" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base, _ = os.UserCacheDir()
		}
		root = filepath.Join(base, "OwOHost")
	}
	return &winTask{
		run: execRunner{}, root: root, user: name, self: self,
		protect: dpapi(true), unprotect: dpapi(false),
		alive: supervisorAlive, kill: killProcess, start: startInJob(), wait: time.Sleep, version: binaryVersion,
		elevated: func() bool { return windows.GetCurrentProcessToken().IsElevated() }, programFiles: os.Getenv("ProgramFiles"), programData: os.Getenv("ProgramData"),
	}
}

// dpapi encrypts for the current Windows user: another account cannot read the result.
func dpapi(encrypt bool) func([]byte) ([]byte, error) {
	return func(in []byte) ([]byte, error) {
		if len(in) == 0 {
			return nil, errors.New("nothing to protect")
		}
		src := windows.DataBlob{Size: uint32(len(in)), Data: &in[0]}
		var dst windows.DataBlob
		var err error
		if encrypt {
			err = windows.CryptProtectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &dst)
		} else {
			err = windows.CryptUnprotectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &dst)
		}
		if err != nil {
			return nil, err
		}
		defer windows.LocalFree(windows.Handle(unsafe.Pointer(dst.Data)))
		return append([]byte(nil), unsafe.Slice(dst.Data, dst.Size)...), nil
	}
}

// supervisorAlive checks that pid is a running owohostctl, so a reused pid is not mistaken for it.
func supervisorAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if windows.GetExitCodeProcess(h, &code) != nil || code != 259 { // STILL_ACTIVE
		return false
	}
	name := make([]uint16, windows.MAX_PATH)
	size := uint32(len(name))
	if windows.QueryFullProcessImageName(h, 0, &name[0], &size) != nil {
		return false
	}
	// An update renames the running supervisor to owohostctl.exe.previous.
	return strings.HasPrefix(strings.ToLower(filepath.Base(windows.UTF16ToString(name[:size]))), "owohostctl.exe")
}

func killProcess(pid int) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}

type winProcess struct {
	cmd *exec.Cmd
}

func (p *winProcess) Wait() (int, error) {
	err := p.cmd.Wait()
	if err == nil {
		return 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	return -1, err
}
func (p *winProcess) Kill() error { return p.cmd.Process.Kill() }
func (p *winProcess) PID() int    { return p.cmd.Process.Pid }

// startInJob starts children hidden and puts them in one job object that is configured to kill
// them all when the supervisor exits, however it exits. A stopped task therefore leaves no
// orphan panel holding the port.
func startInJob() Starter {
	job, err := windows.CreateJobObject(nil, nil)
	if err == nil {
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	}
	return func(spec ChildSpec, out io.Writer) (Process, error) {
		cmd := exec.Command(spec.Exe, spec.Args...)
		cmd.Dir = spec.Dir
		cmd.Env = append(os.Environ(), spec.Env...)
		cmd.Stdout, cmd.Stderr = out, out
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		if job != 0 && err == nil {
			h, herr := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
			if herr == nil {
				windows.AssignProcessToJobObject(job, h)
				windows.CloseHandle(h)
			}
		}
		return &winProcess{cmd}, nil
	}
}
