package ctl

import (
	"os"
	"slices"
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
	// The last line counts when a key is there twice, as it does for systemd.
	for i, l := range slices.Backward(e.lines) {
		if k, _, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) == key && !strings.HasPrefix(strings.TrimSpace(l), "#") {
			return i
		}
	}
	return -1
}

func (e *EnvFile) Get(key string) string {
	if i := e.index(key); i >= 0 {
		_, v, _ := strings.Cut(e.lines[i], "=")
		if read, ok := parseEnvValue(v); ok {
			return read
		}
		// Versions before this one wrote a password such as 'Abc-123 without quotes. systemd misreads
		// it; the next Set writes it properly.
		return strings.TrimSpace(v)
	}
	return ""
}

func (e *EnvFile) Set(key, value string) {
	line := key + "=" + quoteEnv(value)
	if i := e.index(key); i >= 0 {
		e.lines[i] = line
		return
	}
	e.lines = append(e.lines, line)
}

func (e *EnvFile) String() string { return strings.Join(e.lines, "\n") + "\n" }

// quoteEnv writes value so that systemd reads back the same text, in double quotes only when needed.
func quoteEnv(value string) string {
	if read, ok := parseEnvValue(value); ok && read == value {
		return value
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
}

// parseEnvValue reads the value of one line as systemd does for an EnvironmentFile: quotes count
// only where a value begins, and a backslash takes the next character as it is. It reports false for
// an open quote or a backslash at the end, which would make systemd read on into the next line.
func parseEnvValue(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	var out strings.Builder
	var quote byte
	plain := false // inside unquoted text, where quotes are ordinary characters
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == '\\' && quote != '\'':
			if i++; i == len(raw) {
				return "", false
			}
			if quote == 0 {
				plain = true
			} else if !strings.ContainsRune("\"\\`$", rune(raw[i])) {
				out.WriteByte('\\')
			}
			out.WriteByte(raw[i])
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && !plain && (c == '"' || c == '\''):
			quote = c
		case quote == 0 && !plain && (c == ' ' || c == '\t'):
		default:
			plain = plain || quote == 0
			out.WriteByte(c)
		}
	}
	return out.String(), quote == 0
}
