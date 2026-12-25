//go:build !linux

package vmware

// Windows does not tell another program's command line without more rights: the task manager ends it.
func endProcess(string) (string, error) { return "unsupported", nil }
