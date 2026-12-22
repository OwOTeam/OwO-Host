package manage

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"owohost/internal/images"
	"owohost/internal/vmx"
	"owohost/internal/vnc"
	"owohost/internal/winsetup"
)

// windows11 is the guest that needs a TPM the panel cannot add.
const windows11 = "windows11-64"

// What Windows 11 Setup asks for besides the TPM.
const (
	minWindowsCPU       = 2
	minWindowsMemoryMiB = 4096
	minWindowsDiskGiB   = 64
)

// answerDisc is the CD image with the answer file, in the machine's folder.
const answerDisc = "owohost-setup.iso"

// WindowsSetup asks for an unattended installation of Windows 11 without a TPM.
type WindowsSetup struct {
	Edition int    // index in the installer
	User    string // the local account to create, without a password
}

// windowsOK checks what only Windows 11 needs: the user has seen what works differently without a
// TPM, and an unattended installation has what Setup asks for.
func (n NewMachine) windowsOK() string {
	if n.Guest != windows11 {
		if n.Windows != nil {
			return "invalidSpec"
		}
		return ""
	}
	if !n.Acknowledged {
		return "limitsNotAccepted"
	}
	if w := n.Windows; w != nil && (n.Firmware != "efi" || n.Image == "" || !winsetup.ValidUser(w.User) ||
		n.CPU < minWindowsCPU || n.MemoryMiB < minWindowsMemoryMiB || n.DiskGiB < minWindowsDiskGiB) {
		return "invalidSpec"
	}
	return ""
}

// WindowsMedia reads the Windows 11 editions of an image in the library. Codes: notFound, notWindows11.
func (s *Service) WindowsMedia(name string) (winsetup.Media, string) {
	path, err := s.images.Path(name)
	if err != nil {
		return winsetup.Media{}, "notFound"
	}
	media, err := winsetup.ReadMedia(path)
	switch {
	case errors.Is(err, winsetup.ErrNotWindows11):
		slog.Info("image has no Windows 11", "image", name, "cause", err)
		return media, "notWindows11"
	case errors.Is(err, images.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return media, "notFound"
	case err != nil:
		slog.Warn("read image", "image", name, "error", err)
		return media, "unavailable"
	}
	return media, ""
}

// answerFor writes the answer file for the chosen edition as a CD image.
func (s *Service) answerFor(image string, w WindowsSetup) ([]byte, string) {
	media, code := s.WindowsMedia(image)
	if code != "" {
		return nil, code
	}
	i := slices.IndexFunc(media.Editions, func(e winsetup.Edition) bool { return e.Index == w.Edition })
	if i < 0 {
		return nil, "invalidSpec"
	}
	answer, err := winsetup.Answer(media, media.Editions[i], w.User)
	if err != nil {
		slog.Error("write answer file", "error", err)
		return nil, "saveFailed"
	}
	return winsetup.Disc(answer), ""
}

// prepareWindows attaches the answer disc and turns on Secure Boot, which needs no TPM, and the web
// console, through which the panel answers the installer's "press any key".
func (s *Service) prepareWindows(f *vmx.File, dir string, disc []byte) string {
	if err := os.WriteFile(filepath.Join(dir, answerDisc), disc, 0o640); err != nil {
		slog.Error("create machine", "error", err)
		return "saveFailed"
	}
	// A relative name: a machine that is moved takes its disc along.
	if _, err := f.AddCD(answerDisc); err != nil {
		return "saveFailed"
	}
	if errors.Join(f.SetOption("secureBoot", "on"), f.SetOption("console", "on")) != nil {
		return "saveFailed"
	}
	return s.consoleAddress(f, "")
}

// removeAnswerDisc detaches the answer disc from a copy: the file stays with the original.
func removeAnswerDisc(f *vmx.File) (changed bool) {
	for _, cd := range f.Hardware().CDs {
		if strings.EqualFold(filepath.Base(cd.Image), answerDisc) {
			f.Remove(cd.Slot)
			changed = true
		}
	}
	return changed
}

// The installer waits five seconds for a key. The panel presses one from the moment the console
// answers until well after that. It is a letter, not Enter: on a fast host Windows Setup may be on
// the screen already, with its Cancel button focused.
const (
	consoleWait = 20 * time.Second
	keyInterval = time.Second
	keyPresses  = 25
)

// StartInstall powers a new machine on and gets it past the installer's "press any key", in the
// background. The code says why it could not be powered on.
func (s *Service) StartInstall(ctx context.Context, id string) string {
	m, ok := s.find(id)
	if !ok {
		return "notFound"
	}
	port, password, code := s.Console(id)
	if code != "" {
		return code
	}
	if code := s.guard.Do(ctx, m, "on", ""); code != "" {
		return code
	}
	s.machines.Refresh(ctx)
	go func() {
		conn, err := dialConsole(port)
		if err == nil {
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(consoleWait + keyPresses*keyInterval))
			err = vnc.PressKey(conn, password, vnc.KeyX, keyInterval, keyPresses)
		}
		if err != nil {
			slog.Warn("could not press a key for the installer", "vm", m.Name, "error", err)
		}
	}()
	return ""
}

// dialConsole waits for VMware to open the console's port.
func dialConsole(port int) (net.Conn, error) {
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	for deadline := time.Now().Add(consoleWait); ; time.Sleep(200 * time.Millisecond) {
		conn, err := net.DialTimeout("tcp", address, time.Second)
		if err == nil || time.Now().After(deadline) {
			return conn, err
		}
	}
}
