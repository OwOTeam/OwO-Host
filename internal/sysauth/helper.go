//go:build !windows

// Package sysauth checks passwords against this host's accounts. On Linux the root helper does it
// (the panel cannot read /etc/shadow); on Windows the panel asks Windows itself.
package sysauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"owohost/internal/auth"
	"owohost/internal/hostadmin"
)

type helper struct{ c *hostadmin.Client }

// New returns the host's account database, reached through the root helper.
func New(c *hostadmin.Client) auth.Verifier { return helper{c} }

func (h helper) Verify(ctx context.Context, name, password string) (auth.Account, error) {
	body, _ := json.Marshal(map[string]string{"user": name, "password": password})
	status, data, err := h.c.Do(ctx, http.MethodPost, "/auth/verify", body)
	return answer(status, data, err, auth.ErrWrongPassword)
}

func (h helper) Lookup(ctx context.Context, name string) (auth.Account, error) {
	status, data, err := h.c.Do(ctx, http.MethodGet, "/auth/users/"+url.PathEscape(name), nil)
	return answer(status, data, err, auth.ErrNoAccount)
}

// answer turns the helper's reply into an account; refused is what a 401 or 404 means.
func answer(status int, data []byte, err error, refused error) (auth.Account, error) {
	var a auth.Account
	switch {
	case err != nil, status == http.StatusServiceUnavailable:
		return a, errors.Join(auth.ErrUnavailable, err)
	case status == http.StatusUnauthorized, status == http.StatusNotFound:
		return a, refused
	case status != http.StatusOK:
		return a, errors.Join(auth.ErrUnavailable, errors.New(string(data)))
	}
	var mark struct {
		Mark string `json:"mark"` // missing from an older helper
	}
	if err := errors.Join(json.Unmarshal(data, &a), json.Unmarshal(data, &mark)); err != nil || a.Name == "" {
		return auth.Account{}, errors.Join(auth.ErrUnavailable, err)
	}
	a.Mark = mark.Mark
	return a, nil
}

// Directory lists who could sign in and their groups, from the helper.
func (h helper) Directory(ctx context.Context) ([]auth.Account, []string, error) {
	status, data, err := h.c.Do(ctx, http.MethodGet, "/auth/directory", nil)
	if err != nil || status != http.StatusOK {
		return nil, nil, errors.Join(auth.ErrUnavailable, err)
	}
	var body struct {
		Users  []auth.Account `json:"users"`
		Groups []string       `json:"groups"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return nil, nil, err
	}
	return body.Users, body.Groups, nil
}
