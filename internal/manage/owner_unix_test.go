//go:build !windows

package manage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Being inside a VM folder is not enough: the .vmx has to be the panel user's own.
func TestRegisterExistingTakesOnlyThePanelUsersFiles(t *testing.T) {
	s, _, root, _ := setup(t)
	ctx := context.Background()
	dir := filepath.Join(root, "vms", "Moved")
	os.MkdirAll(dir, 0o750)
	vmxPath := filepath.Join(dir, "Moved.vmx")
	os.WriteFile(vmxPath, []byte(base), 0o600)
	own := os.Geteuid()
	panelUser = func() int { return own + 1 }
	defer func() { panelUser = os.Geteuid }()
	if id, code := s.RegisterExisting(ctx, vmxPath); code != "notOwned" || id != "" {
		t.Fatal(id, code)
	}
	panelUser = os.Geteuid
	if own != 0 {
		// A link in the folder does not make another user's file the panel's.
		link := filepath.Join(dir, "Link.vmx")
		if err := os.Symlink("/etc/passwd", link); err != nil {
			t.Fatal(err)
		}
		if _, code := s.RegisterExisting(ctx, link); code != "notOwned" {
			t.Fatal(code)
		}
	}
	if _, code := s.RegisterExisting(ctx, vmxPath); code != "" {
		t.Fatal(code)
	}
}
