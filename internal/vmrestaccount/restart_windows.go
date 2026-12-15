package vmrestaccount

import (
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Restart ends vmrest when owohostctl runs it, so its supervisor starts it again with the new account.
// A vmrest someone else started is left alone. false means nothing was restarted.
func Restart() bool {
	if os.Getenv("OWOHOST_VMREST_MANAGED") != "1" {
		return false
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	restarted := false
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "vmrest.exe") {
			continue
		}
		process, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, entry.ProcessID)
		if err != nil {
			continue // another user's
		}
		if windows.TerminateProcess(process, 1) == nil {
			restarted = true
		}
		windows.CloseHandle(process)
	}
	return restarted
}
