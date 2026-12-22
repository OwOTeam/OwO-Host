//go:build !windows

package agent

// readable is a program's output as text; see readable_windows.go.
func readable(out string) string { return out }
