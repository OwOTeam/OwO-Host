//go:build !windows

package vmx

// Only Windows brings the conversion for its code pages. Elsewhere such a file, brought over from a
// Windows host, can still be edited as long as the new values are plain ASCII.
var (
	fromPage = func(string, int) (string, bool) { return "", false }
	toPage   = func(string, int) (string, bool) { return "", false }
)
