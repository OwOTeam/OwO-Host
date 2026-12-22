// Package vmrestaccount sets up the account the panel uses to talk to vmrest: it runs `vmrest -C`
// on a pseudo terminal, keeps the credentials the settings page was given, and restarts vmrest.
package vmrestaccount

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"owohost/internal/pty"
	"owohost/internal/secret"
)

var (
	ErrUsername = errors.New("invalid user name")
	ErrPassword = errors.New("password does not meet vmrest's rules")
)

const specials = "!#$%&'()*+,-./:;<=>?@[]^_`{|}~"

// Valid checks what `vmrest -C` asks: 8 to 12 characters with an upper case letter, a lower case
// letter, a digit and a special character. The user name is one plain word.
func Valid(user, password string) error {
	if user == "" || len(user) > 32 || strings.ContainsFunc(user, func(r rune) bool { return r > unicode.MaxASCII || !unicode.IsGraphic(r) || r == ' ' }) {
		return ErrUsername
	}
	var upper, lower, digit, special bool
	for _, r := range password {
		switch {
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= '0' && r <= '9':
			digit = true
		case strings.ContainsRune(specials, r):
			special = true
		default:
			return ErrPassword
		}
	}
	if len(password) < 8 || len(password) > 12 || !upper || !lower || !digit || !special {
		return ErrPassword
	}
	return nil
}

// ConfigPath is where vmrest keeps its account for the user running it.
func ConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(home, "vmrest.cfg"), nil
	}
	return filepath.Join(home, ".vmrestCfg"), nil
}

// Exists reports whether an account was set up before; creating one replaces it.
func Exists() bool {
	path, err := ConfigPath()
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Size() > 0
}

// Create runs command (vmrest, or a wrapper that starts it as another user) with -C and answers its
// questions. vmrest replaces an existing account without asking, so callers ask first. Errors never
// contain the password.
func Create(ctx context.Context, command []string, env []string, user, password string) error {
	if err := Valid(user, password); err != nil {
		return err
	}
	args := append(slices.Clone(command[1:]), "-C")
	p, err := pty.Start(pty.Command{Path: command[0], Args: args, Env: env}, 200, 40)
	if err != nil {
		return fmt.Errorf("start vmrest: %w", err)
	}
	defer p.Close()
	chunks := make(chan string)
	go func() {
		defer close(chunks)
		buf := make([]byte, 4096)
		for {
			n, err := p.Read(buf)
			if n > 0 {
				select {
				case chunks <- string(buf[:n]):
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return answer(ctx, chunks, p, user, password)
}

// answer waits for each prompt in turn and types the reply.
func answer(ctx context.Context, output <-chan string, input io.Writer, user, password string) error {
	seen := ""
	steps := []struct{ prompt, reply string }{
		{"Username:", user}, {"New password:", password}, {"Retype new password:", password}, {"Credential updated successfully", ""},
	}
	for _, step := range steps {
		for {
			if i := strings.Index(seen, step.prompt); i >= 0 {
				seen = seen[i+len(step.prompt):]
				break
			}
			if strings.Contains(seen, "does not meet complexity") {
				return ErrPassword
			}
			select {
			case chunk, ok := <-output:
				if !ok {
					return fmt.Errorf("vmrest ended before %q", step.prompt)
				}
				seen += chunk
			case <-ctx.Done():
				return fmt.Errorf("vmrest did not show %q in time", step.prompt)
			}
		}
		if step.reply != "" {
			if _, err := io.WriteString(input, step.reply+"\r"); err != nil {
				return err
			}
		}
	}
	return nil
}

// Saved is the account given on the settings page. Base marks the command line's account at that
// time: when owohostctl or the environment changes it, the command line wins.
type saved struct {
	User       string `json:"user"`
	Protection string `json:"protection"`
	Password   []byte `json:"password"`
	Base       string `json:"base"`
}

func base(user, password string) string {
	sum := sha256.Sum256([]byte(user + "\x00" + password))
	return hex.EncodeToString(sum[:8])
}

// Store is vmrest.json in the data directory, readable by the panel's user only.
type Store struct{ path string }

func Open(dataDir string) Store { return Store{filepath.Join(dataDir, "vmrest.json")} }

// Save keeps the account, protected for this user where the system can.
func (s Store) Save(user, password, envUser, envPassword string) error {
	blob, protection, err := secret.Protect([]byte(password))
	if err != nil {
		return err
	}
	data, err := json.Marshal(saved{user, protection, blob, base(envUser, envPassword)})
	if err != nil {
		return err
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, s.path)
}

// Forget drops the saved account, so the command line's applies.
func (s Store) Forget() error {
	if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Effective is the account to use: the saved one while the command line's has not changed.
func (s Store) Effective(envUser, envPassword string) (user, password string) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return envUser, envPassword
	}
	var v saved
	if json.Unmarshal(data, &v) != nil || v.Base != base(envUser, envPassword) {
		return envUser, envPassword
	}
	plain, err := secret.Unprotect(v.Password, v.Protection)
	if err != nil {
		return envUser, envPassword
	}
	return v.User, string(plain)
}
