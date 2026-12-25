package sysauth

import (
	"context"
	"errors"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"owohost/internal/auth"
	"owohost/internal/hostadmin"
)

// On Windows any process may check a local account's password, so the panel asks Windows itself.
type logon struct{ changed *changes }

// New returns the local accounts of this Windows machine; the helper is not needed for it.
func New(*hostadmin.Client) auth.Verifier { return logon{&changes{}} }

var (
	procLogonUser             = windows.NewLazySystemDLL("advapi32.dll").NewProc("LogonUserW")
	procNetUserGetLocalGroups = windows.NewLazySystemDLL("netapi32.dll").NewProc("NetUserGetLocalGroups")
)

const (
	logonNetwork     = 3 // checks the password without starting a desktop session
	providerDefault  = 0
	privAdmin        = 2 // USER_PRIV_ADMIN: a member of Administrators
	accountDisabled  = 0x2
	accountLockedOut = 0x10
	includeIndirect  = 1
	maxPreferred     = 0xFFFFFFFF
)

// userInfo1 is USER_INFO_1.
type userInfo1 struct {
	Name, Password *uint16
	PasswordAge    uint32
	Priv           uint32
	HomeDir        *uint16
	Comment        *uint16
	Flags          uint32
	ScriptPath     *uint16
}

func (l logon) Verify(ctx context.Context, name, password string) (auth.Account, error) {
	user, err1 := windows.UTF16PtrFromString(name)
	domain, _ := windows.UTF16PtrFromString(".")
	secret, err2 := windows.UTF16PtrFromString(password)
	if err1 != nil || err2 != nil {
		return auth.Account{}, auth.ErrWrongPassword
	}
	// Read before the check: a password changed in between leaves the old mark, and the session ends.
	before, _ := l.Lookup(ctx, name)
	var token windows.Token
	ok, _, _ := procLogonUser.Call(uintptr(unsafe.Pointer(user)), uintptr(unsafe.Pointer(domain)), uintptr(unsafe.Pointer(secret)), logonNetwork, providerDefault, uintptr(unsafe.Pointer(&token)))
	if ok == 0 {
		return auth.Account{}, auth.ErrWrongPassword
	}
	token.Close()
	a, err := l.Lookup(ctx, name)
	if errors.Is(err, auth.ErrNoAccount) {
		return a, auth.ErrWrongPassword
	}
	a.Mark = before.Mark
	return a, err
}

func (l logon) Lookup(_ context.Context, name string) (auth.Account, error) {
	user, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return auth.Account{}, auth.ErrNoAccount
	}
	var buf *byte
	if err := windows.NetUserGetInfo(nil, user, 1, &buf); err != nil {
		return auth.Account{}, auth.ErrNoAccount
	}
	info := (*userInfo1)(unsafe.Pointer(buf))
	a := auth.Account{Name: windows.UTF16PtrToString(info.Name), Groups: []string{}, Super: info.Priv == privAdmin}
	a.Mark = l.changed.mark(a.Name, time.Now(), info.PasswordAge)
	blocked := info.Flags&(accountDisabled|accountLockedOut) != 0
	windows.NetApiBufferFree(buf)
	if blocked {
		return auth.Account{}, auth.ErrNoAccount
	}
	var groups *byte
	var read, total uint32
	if status, _, _ := procNetUserGetLocalGroups.Call(0, uintptr(unsafe.Pointer(user)), 0, includeIndirect, uintptr(unsafe.Pointer(&groups)), maxPreferred, uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&total))); status == 0 && groups != nil {
		for _, g := range unsafe.Slice((**uint16)(unsafe.Pointer(groups)), read) {
			a.Groups = append(a.Groups, windows.UTF16PtrToString(g))
		}
		windows.NetApiBufferFree(groups)
	}
	return a, nil
}
