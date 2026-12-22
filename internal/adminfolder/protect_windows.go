// Package adminfolder makes the folders the privileged helper trusts. Windows lets every user create
// folders in ProgramData, so one that is already there may be somebody else's.
package adminfolder

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"owohost/internal/i18n"
)

// Protect makes dir, or takes the one that is there when an administrator made it, and gives it a
// fresh access list: SYSTEM and Administrators, plus the entries in extra. Nothing is inherited, so
// other users cannot reach what is inside. The panel's folder in ProgramData above it is treated the
// same way first, so nobody can put another folder in its place.
func Protect(dir, extra string) error {
	if parent := filepath.Dir(dir); strings.EqualFold(parent, filepath.Join(os.Getenv("ProgramData"), "OwOHost")) {
		// Users may pass through and look: the panel's user needs to reach the socket below.
		if err := protect(parent, "(A;;GRGX;;;BU)"); err != nil {
			return err
		}
	} else if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	return protect(dir, extra)
}

func protect(dir, extra string) error {
	sd, err := windows.SecurityDescriptorFromString("O:BAD:P(A;OICI;GA;;;SY)(A;OICI;GA;;;BA)" + extra)
	if err != nil {
		return err
	}
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	if err := windows.CreateDirectory(path, &sa); err == nil {
		return nil
	} else if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return &os.PathError{Op: "mkdir", Path: dir, Err: err}
	}
	// Everything below goes through one handle to the folder itself, never to where a link leads.
	h, err := windows.CreateFile(path, windows.READ_CONTROL|windows.WRITE_DAC|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: dir, Err: err}
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return i18n.Errorf("%s is a link or a file, not a folder. Delete it and try again", dir)
	}
	current, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := current.Owner()
	if err != nil {
		return err
	}
	if !owner.IsWellKnown(windows.WinLocalSystemSid) && !owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
		return i18n.Errorf("%s was not created by an administrator, so other users may have put files in it. Check what is inside, delete the folder and try again", dir)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}
