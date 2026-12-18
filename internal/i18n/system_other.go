//go:build !windows

package i18n

// systemTag is empty elsewhere: the locale variables are the system's setting.
func systemTag() string { return "" }
