package vmstats

import (
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

func NewSource() Source { return &windowsSource{pids: map[string]uint32{}} }

// windowsSource finds a VM's process by asking Windows which process holds the VM's
// files open. Reading a process command line needs more rights than this service has.
type windowsSource struct {
	mu   sync.Mutex
	pids map[string]uint32
}

func (w *windowsSource) CPUTime(path string) (Reading, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if pid, ok := w.pids[path]; ok {
		if r, err := vmxTime(pid); err == nil {
			return r, nil
		}
		delete(w.pids, path)
	}
	for _, pid := range filesHeldBy(path) {
		if r, err := vmxTime(pid); err == nil {
			w.pids[path] = pid
			return r, nil
		}
	}
	return Reading{}, ErrNotRunning
}

// vmxTime reads kernel plus user time of a vmware-vmx process.
func vmxTime(pid uint32) (Reading, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return Reading{}, err
	}
	defer windows.CloseHandle(h)
	name := make([]uint16, windows.MAX_PATH)
	size := uint32(len(name))
	if err := windows.QueryFullProcessImageName(h, 0, &name[0], &size); err != nil {
		return Reading{}, err
	}
	if !strings.EqualFold(filepath.Base(windows.UTF16ToString(name[:size])), "vmware-vmx.exe") {
		return Reading{}, ErrNotRunning
	}
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return Reading{}, err
	}
	// Filetime counts 100 ns units.
	total := float64(uint64(kernel.HighDateTime)<<32|uint64(kernel.LowDateTime)) +
		float64(uint64(user.HighDateTime)<<32|uint64(user.LowDateTime))
	instance := strconv.FormatUint(uint64(pid), 10) + ":" +
		strconv.FormatInt(created.Nanoseconds(), 10)
	return Reading{total / 1e7, instance}, nil
}

var restartManager = windows.NewLazySystemDLL("rstrtmgr.dll")

// rmProcessInfo mirrors RM_PROCESS_INFO.
type rmProcessInfo struct {
	Pid         uint32
	StartLow    uint32
	StartHigh   uint32
	AppName     [256]uint16
	ServiceName [64]uint16
	AppType     int32
	AppStatus   uint32
	SessionID   uint32
	Restartable int32
}

// filesHeldBy lists processes that keep any of the VM's state files open. A running
// VM holds its nvram, memory and disk files; a stopped one holds none.
func filesHeldBy(vmx string) []uint32 {
	dir := filepath.Dir(vmx)
	var files []*uint16
	for _, pattern := range []string{"*.nvram", "*.vmem", "*.vmdk"} {
		matches, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, f := range matches {
			if p, err := windows.UTF16PtrFromString(f); err == nil && len(files) < 32 {
				files = append(files, p)
			}
		}
	}
	if len(files) == 0 {
		return nil
	}
	var session uint32
	key := make([]uint16, 33)
	if r, _, _ := restartManager.NewProc("RmStartSession").Call(
		uintptr(unsafe.Pointer(&session)), 0, uintptr(unsafe.Pointer(&key[0]))); r != 0 {
		return nil
	}
	defer restartManager.NewProc("RmEndSession").Call(uintptr(session))
	if r, _, _ := restartManager.NewProc("RmRegisterResources").Call(
		uintptr(session), uintptr(len(files)), uintptr(unsafe.Pointer(&files[0])), 0, 0, 0, 0); r != 0 {
		return nil
	}
	var needed, have, reasons uint32
	// The first call only reports how many entries to expect.
	restartManager.NewProc("RmGetList").Call(uintptr(session),
		uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&have)), 0, uintptr(unsafe.Pointer(&reasons)))
	if needed == 0 {
		return nil
	}
	info := make([]rmProcessInfo, needed)
	have = needed
	if r, _, _ := restartManager.NewProc("RmGetList").Call(uintptr(session),
		uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&have)),
		uintptr(unsafe.Pointer(&info[0])), uintptr(unsafe.Pointer(&reasons))); r != 0 {
		return nil
	}
	pids := make([]uint32, 0, have)
	for _, p := range info[:have] {
		pids = append(pids, p.Pid)
	}
	return pids
}
