package vmware

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"unicode/utf8"
)

var (
	libraryEntry    = regexp.MustCompile(`^(vmlist\d+)\.config\s*=\s*"(.*)"\s*$`)
	libraryEncoding = regexp.MustCompile(`^\.encoding\s*=\s*"(.*)"\s*$`)
)

// DefaultLibrary is where Workstation keeps the list of registered machines for this user.
func DefaultLibrary() string {
	if runtime.GOOS == "windows" {
		if dir := os.Getenv("APPDATA"); dir != "" {
			return filepath.Join(dir, "VMware", "inventory.vmls")
		}
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".vmware", "inventory.vmls")
}

func sameVMX(a, b string) bool {
	a, b = strings.ReplaceAll(a, "\\", "/"), strings.ReplaceAll(b, "\\", "/")
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func ascii(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// unregister drops every line of the entry whose config is vmxPath. The file is edited as bytes,
// because Workstation writes it in the system code page (GBK on Chinese Windows); a non-ASCII path
// can only be matched when the file is UTF-8. The previous file is kept as .owovm.bak.
func unregister(library, vmxPath string) string {
	raw, err := os.ReadFile(library)
	if errors.Is(err, os.ErrNotExist) {
		return "notFound"
	}
	if err != nil {
		slog.Warn("read library", "error", err)
		return "unavailable"
	}
	lines := bytes.Split(raw, []byte("\n"))
	utf8File := true
	entry := ""
	for _, line := range lines {
		text := string(bytes.TrimRight(line, "\r"))
		if m := libraryEncoding.FindStringSubmatch(text); m != nil {
			utf8File = strings.EqualFold(strings.ReplaceAll(m[1], "-", ""), "utf8")
		}
	}
	if !ascii(vmxPath) && !utf8File {
		return "unsupportedPath"
	}
	for _, line := range lines {
		m := libraryEntry.FindStringSubmatch(string(bytes.TrimRight(line, "\r")))
		if m != nil && (utf8File || ascii(m[2])) && utf8.ValidString(m[2]) && sameVMX(m[2], vmxPath) {
			entry = m[1] + "."
			break
		}
	}
	if entry == "" {
		return "notFound"
	}
	var kept [][]byte
	for _, line := range lines {
		if !bytes.HasPrefix(line, []byte(entry)) {
			kept = append(kept, line)
		}
	}
	info, err := os.Stat(library)
	if err != nil {
		return "unavailable"
	}
	if err := os.WriteFile(library+".owovm.bak", raw, info.Mode().Perm()); err != nil {
		slog.Warn("back up library", "error", err)
		return "saveFailed"
	}
	temp := library + ".owovm.tmp"
	if err := os.WriteFile(temp, bytes.Join(kept, []byte("\n")), info.Mode().Perm()); err != nil {
		os.Remove(temp)
		return "saveFailed"
	}
	if err := os.Rename(temp, library); err != nil {
		os.Remove(temp)
		return "saveFailed"
	}
	return ""
}
