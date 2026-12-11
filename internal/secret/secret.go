// Package secret keeps small secrets, such as an SMTP password, from lying around in plain text
// where the operating system offers a way to prevent it.
package secret

import "errors"

// ErrUnreadable means the data was protected for another user or machine, or is damaged.
var ErrUnreadable = errors.New("secret cannot be read")

// Protect returns the secret in a form that is safe to write to disk, and names the form.
// On Windows it is encrypted for the current user; elsewhere it is returned as it is and the
// file holding it must be readable by its owner only.
func Protect(plain []byte) (blob []byte, kind string, err error) { return protect(plain) }

// Unprotect reverses Protect. kind comes from the same call.
func Unprotect(blob []byte, kind string) ([]byte, error) { return unprotect(blob, kind) }
