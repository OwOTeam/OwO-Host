// Package shell finds the shells installed on this host and prepares what a terminal runs them with.
package shell

import (
	"os"
	"path/filepath"
	"strings"
)

// Program is a shell the terminal page offers.
type Program struct {
	ID   string   `json:"id"`   // "local:<name>"
	Name string   `json:"name"` // shown to the user
	Path string   `json:"path"`
	Args []string `json:"args,omitempty"`
}

// Env is the panel's environment without its own settings, which hold the vmrest password and
// webhook keys, plus what a colour terminal needs. OWOVM_ is their name from before the rename.
func Env() []string {
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(key)
		if strings.HasPrefix(upper, "OWOHOST_") || strings.HasPrefix(upper, "OWOVM_") || strings.EqualFold(key, "TERM") || strings.EqualFold(key, "COLORTERM") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "TERM=xterm-256color", "COLORTERM=truecolor")
	if os.Getenv("LANG") == "" && os.Getenv("LC_ALL") == "" && filepath.Separator == '/' {
		env = append(env, "LANG=C.UTF-8")
	}
	return env
}

// Home is where a terminal starts.
func Home() string {
	if dir, err := os.UserHomeDir(); err == nil {
		return dir
	}
	return ""
}

// Custom checks a program the administrator typed: it must be an absolute path to an existing file.
// Arguments are kept as a list and never pass through a shell.
func Custom(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && (filepath.Separator == '\\' || info.Mode().Perm()&0o111 != 0)
}
