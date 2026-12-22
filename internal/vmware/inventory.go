package vmware

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
)

// DefaultInventory is Workstation's list of machines for this user on Linux, "" elsewhere.
func DefaultInventory() string {
	home, err := os.UserHomeDir()
	if err != nil || runtime.GOOS != "linux" {
		return ""
	}
	return filepath.Join(home, ".vmware", "inventory.vmls")
}

// startInventory writes an empty list of machines when there is none, and reports whether it did.
// Workstation's window makes the file when it first opens; on a host without a desktop that never
// happens, and vmrest then refuses to register machines. An existing file is never touched.
func (c *Client) startInventory() bool {
	if c.Inventory == "" {
		return false
	}
	f, err := os.OpenFile(c.Inventory, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return false
	}
	_, err = f.WriteString(".encoding = \"UTF-8\"\nindex.count = \"0\"\n")
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err != nil {
		slog.Warn("create Workstation's inventory", "error", err)
		os.Remove(c.Inventory)
		return false
	}
	slog.Info("created Workstation's empty inventory", "file", c.Inventory)
	return true
}
