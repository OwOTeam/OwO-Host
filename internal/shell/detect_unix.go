//go:build !windows

package shell

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// Detect lists the login shells in /etc/shells that exist, the user's own first.
func Detect() []Program {
	var paths []string
	if own := os.Getenv("SHELL"); own != "" {
		paths = append(paths, own)
	}
	if f, err := os.Open("/etc/shells"); err == nil {
		defer f.Close()
		scan := bufio.NewScanner(f)
		for scan.Scan() {
			if line := strings.TrimSpace(scan.Text()); strings.HasPrefix(line, "/") {
				paths = append(paths, line)
			}
		}
	}
	paths = append(paths, "/bin/sh")
	var found []Program
	seen := map[string]bool{}
	for _, path := range paths {
		real, err := filepath.EvalSymlinks(path)
		name := filepath.Base(path)
		if err != nil || seen[real] || seen["name:"+name] || !executable(real) {
			continue
		}
		seen[real], seen["name:"+name] = true, true
		found = append(found, Program{ID: "local:" + name, Name: name, Path: path, Args: []string{"-l"}})
	}
	return found
}
