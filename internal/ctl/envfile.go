package ctl

import (
	"os"
	"strings"
)

// Setting reads OWOHOST_<name> from the environment, or OWOVM_<name>, its name before the rename to
// OwO! Host. The old name is read until the release that follows the rename.
func Setting(name string) string {
	if v, ok := os.LookupEnv("OWOHOST_" + name); ok {
		return v
	}
	return os.Getenv("OWOVM_" + name)
}

// EnvFile edits a KEY=value file such as /etc/owohost/env without disturbing comments,
// order or keys it does not know.
type EnvFile struct{ lines []string }

func ParseEnv(text string) *EnvFile {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return &EnvFile{lines: strings.Split(strings.TrimRight(text, "\n"), "\n")}
}

func (e *EnvFile) index(key string) int {
	for i, l := range e.lines {
		if k, _, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) == key && !strings.HasPrefix(strings.TrimSpace(l), "#") {
			return i
		}
	}
	return -1
}

func (e *EnvFile) Get(key string) string {
	if i := e.index(key); i >= 0 {
		_, v, _ := strings.Cut(e.lines[i], "=")
		return unquoteEnv(v)
	}
	return ""
}

func (e *EnvFile) Set(key, value string) {
	line := key + "=" + value
	if i := e.index(key); i >= 0 {
		e.lines[i] = line
		return
	}
	e.lines = append(e.lines, line)
}

func (e *EnvFile) String() string { return strings.Join(e.lines, "\n") + "\n" }

// unquoteEnv drops one pair of surrounding quotes, as systemd does for an EnvironmentFile.
func unquoteEnv(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}
