// Package hostadmin holds the rules for the host's WireGuard interfaces, accounts and SSH login:
// what a valid name or address is and what the generated files say. It runs no programs; the root
// helper in package agent does, and checks every request with these rules first.
package hostadmin

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Error is a failure the panel can show. Code is stable; Detail is a program's own words, if any.
type Error struct {
	Status int    `json:"-"`
	Code   string `json:"error"`
	Detail string `json:"detail,omitempty"`
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}

// Fail makes an Error; status is the HTTP status the helper answers with.
func Fail(status int, code string) *Error { return &Error{Status: status, Code: code} }

// AsError returns err as an *Error, or nil when it is some other failure.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}

// Ordinary accounts: the range useradd hands out by default. Below are system accounts, above are
// nobody and the ranges systemd reserves.
const (
	MinID = 1000
	MaxID = 59999
)

var (
	accountName  = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	existingName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
)

// ValidAccount is the portable user and group name rule (useradd's default, without a trailing $).
func ValidAccount(name string) bool { return accountName.MatchString(name) }

// ExistingAccount also takes names the host already has that the rule for new ones refuses, such as
// john.doe. None can be mistaken for an option, a list or an sshd pattern.
func ExistingAccount(name string) bool { return existingName.MatchString(name) }

// Ordinary says whether an id belongs to an account the panel may change.
func Ordinary(id int) bool { return id >= MinID && id <= MaxID }

// ValidLabel allows a short single-line name for a WireGuard user.
func ValidLabel(name string, max int) bool {
	if name == "" || utf8.RuneCountInString(name) > max || strings.TrimSpace(name) != name {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) })
}

// ValidSecret is a password or passphrase: 10–128 characters without control characters, so it
// stays one line on chpasswd's input.
func ValidSecret(s string) bool {
	n := utf8.RuneCountInString(s)
	return n >= 10 && n <= 128 && !strings.ContainsFunc(s, unicode.IsControl)
}
