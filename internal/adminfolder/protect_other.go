//go:build !windows

package adminfolder

import "os"

// Protect makes the folder; root owns its parent on Linux, and the mode keeps everyone else out.
func Protect(dir, _ string) error { return os.MkdirAll(dir, 0o700) }
