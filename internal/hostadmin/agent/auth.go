package agent

import (
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"owohost/internal/hostadmin"
)

// Signing in to the panel with an account of this host. The password is checked by unix_chkpwd,
// the helper PAM's pam_unix uses itself, so every hash the system accepts works (yescrypt, SHA-512
// crypt) and nothing about hashes lives here. Run as root, it checks any user's password.

// superGroups make an account a full administrator of the panel, as they do of the host.
var superGroups = []string{"sudo", "wheel"}

// loginAccount is a user who could sign in: root or an ordinary user, with a usable password.
type loginAccount struct {
	Name   string   `json:"name"`
	UID    int      `json:"uid"`
	Groups []string `json:"groups"`
	Super  bool     `json:"super"`
}

// usable reads /etc/shadow: who has a password that is set, not locked and not expired.
func (a *Agent) usable() (map[string]bool, error) {
	data, err := os.ReadFile(a.Paths.Shadow)
	if err != nil {
		return nil, err
	}
	today := int(a.Now().Unix() / 86400)
	out := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, ":")
		if len(f) < 2 || f[1] == "" || f[1] == "*" || strings.HasPrefix(f[1], "!") {
			continue
		}
		if len(f) > 7 && f[7] != "" {
			if expires, err := strconv.Atoi(f[7]); err == nil && expires <= today {
				continue
			}
		}
		out[f[0]] = true
	}
	return out, nil
}

// loginAccounts lists everyone who could sign in.
func (a *Agent) loginAccounts() ([]loginAccount, accountsFile, error) {
	f, err := a.readAccounts()
	if err != nil {
		return nil, f, err
	}
	ok, err := a.usable()
	if err != nil {
		return nil, f, err
	}
	list := []loginAccount{}
	for _, u := range f.users {
		if !ok[u.Name] || (u.UID != 0 && !hostadmin.Ordinary(u.UID)) {
			continue
		}
		acc := loginAccount{Name: u.Name, UID: u.UID, Groups: []string{}, Super: u.UID == 0}
		for _, g := range f.groups {
			if g.GID == u.GID || slices.Contains(g.Members, u.Name) {
				acc.Groups = append(acc.Groups, g.Name)
				acc.Super = acc.Super || slices.Contains(superGroups, g.Name)
			}
		}
		list = append(list, acc)
	}
	return list, f, nil
}

func (a *Agent) loginAccount(name string) (loginAccount, error) {
	list, _, err := a.loginAccounts()
	if err != nil {
		return loginAccount{}, err
	}
	i := slices.IndexFunc(list, func(u loginAccount) bool { return u.Name == name })
	if i < 0 {
		return loginAccount{}, hostadmin.Fail(http.StatusNotFound, "noAccount")
	}
	return list[i], nil
}

// verifyLogin checks a password. Every refusal looks the same, so it tells a guesser nothing.
func (a *Agent) verifyLogin(r *http.Request) (any, error) {
	var body struct {
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	wrong := hostadmin.Fail(http.StatusUnauthorized, "wrongPassword")
	if !hostadmin.ValidAccount(body.User) || body.Password == "" || len(body.Password) > 512 || strings.ContainsRune(body.Password, 0) {
		return nil, wrong
	}
	if !a.Run.Has("unix_chkpwd") {
		return nil, hostadmin.Fail(http.StatusServiceUnavailable, "authUnavailable")
	}
	acc, err := a.loginAccount(body.User)
	if hostadmin.AsError(err) != nil {
		return nil, wrong
	}
	if err != nil {
		return nil, err
	}
	// The password goes on stdin, never on the command line, ended by a NUL as pam_unix sends it.
	if _, err := a.run(r.Context(), 10*time.Second, body.Password+"\x00", "wrongPassword", "unix_chkpwd", acc.Name, "nonull"); err != nil {
		return nil, wrong
	}
	return acc, nil
}

func (a *Agent) lookupLogin(r *http.Request) (any, error) {
	name := r.PathValue("name")
	if !hostadmin.ValidAccount(name) {
		return nil, hostadmin.Fail(http.StatusNotFound, "noAccount")
	}
	return a.loginAccount(name)
}

// directory lists who could sign in and the groups they are in, for the panel's access list.
func (a *Agent) directory(r *http.Request) (any, error) {
	users, f, err := a.loginAccounts()
	if err != nil {
		return nil, err
	}
	groups := []string{}
	for _, g := range f.groups {
		if hostadmin.Ordinary(g.GID) || slices.ContainsFunc(users, func(u loginAccount) bool { return slices.Contains(u.Groups, g.Name) }) {
			groups = append(groups, g.Name)
		}
	}
	return map[string]any{"schemaVersion": 1, "users": users, "groups": groups}, nil
}
