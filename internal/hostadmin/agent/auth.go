package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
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

// superGroups make an account a full administrator of the panel, as they do of the host. Only the
// system's own groups count: one with an ordinary number says nothing about sudo.
var superGroups = []string{"sudo", "wheel"}

// rootGroups are the names that are as good as root on a usual system, whatever number the group has:
// sudo's and polkit's own rules, a daemon's socket and a device's file go by the name. The panel
// neither makes such a group nor changes who is in it. They do not make a full administrator of the
// panel, only superGroups do.
var rootGroups = append([]string{
	"admin",                                 // sudo and polkit on Ubuntu
	"docker", "lxd", "incus-admin", "incus", // containers that may mount the host's disk
	"libvirt", "libvirtd", // system virtual machines with any disk or folder of the host
	"microk8s", // the cluster's administrators
	"disk",     // the raw disks
	"shadow",   // the password hashes
	"kmem",     // the memory
	"staff",    // writes to /usr/local on Debian, which stands first in root's PATH
}, superGroups...)

// sudoGroups are the groups through which u can use sudo, whatever their number.
func (f accountsFile) sudoGroups(u hostadmin.Account) []hostadmin.Group {
	return f.among(u, superGroups)
}

// privileged says whether u is in a group that is as good as root.
func (f accountsFile) privileged(u hostadmin.Account) bool { return len(f.among(u, rootGroups)) > 0 }

// among are the groups with one of these names that u is in.
func (f accountsFile) among(u hostadmin.Account, names []string) []hostadmin.Group {
	var list []hostadmin.Group
	for _, g := range f.groups {
		if slices.Contains(names, g.Name) && f.in(u, g) {
			list = append(list, g)
		}
	}
	return list
}

func (f accountsFile) in(u hostadmin.Account, g hostadmin.Group) bool {
	return g.GID == u.GID || slices.Contains(g.Members, u.Name)
}

func (f accountsFile) super(u hostadmin.Account) bool {
	return u.UID == 0 || slices.ContainsFunc(f.sudoGroups(u), func(g hostadmin.Group) bool { return g.GID < hostadmin.MinID })
}

// loginAccount is a user who could sign in: root or an ordinary user, with a usable password.
type loginAccount struct {
	Name   string   `json:"name"`
	UID    int      `json:"uid"`
	Groups []string `json:"groups"`
	Super  bool     `json:"super"`
}

// signedIn is the answer to a sign-in and to looking its account up later. Mark changes when the
// password does, so the panel can end the sessions from before. The directory leaves it out.
type signedIn struct {
	loginAccount
	Mark string `json:"mark"`
}

// passwordMark is a short digest of a password's hash. The hash, with its random salt, cannot be
// found from it, nor can a guess be tried against it.
func passwordMark(hash string) string {
	sum := sha256.Sum256([]byte("owohost password mark\x00" + hash))
	return hex.EncodeToString(sum[:8])
}

// usable reads /etc/shadow: who has a password that is set and not locked, in an account that has
// not expired, with the password's mark. A password past its maximum age and the inactive days after
// it counts as expired, as it does for PAM.
func (a *Agent) usable() (map[string]string, error) {
	data, err := os.ReadFile(a.Paths.Shadow)
	if err != nil {
		return nil, err
	}
	today := int(a.Now().Unix() / 86400)
	days := func(f []string, i int) (int, bool) {
		if len(f) <= i {
			return 0, false
		}
		n, err := strconv.Atoi(f[i])
		return n, err == nil && n >= 0
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, ":")
		if len(f) < 2 || f[1] == "" || f[1] == "*" || strings.HasPrefix(f[1], "!") {
			continue
		}
		if expires, ok := days(f, 7); ok && expires <= today {
			continue
		}
		changed, ok1 := days(f, 2)
		maxAge, ok2 := days(f, 4)
		inactive, ok3 := days(f, 6)
		if ok1 && ok2 && ok3 && today-changed > maxAge+inactive {
			continue
		}
		out[f[0]] = passwordMark(f[1])
	}
	return out, nil
}

// loginAccounts lists everyone who could sign in.
func (a *Agent) loginAccounts() ([]signedIn, accountsFile, error) {
	f, err := a.readAccounts()
	if err != nil {
		return nil, f, err
	}
	marks, err := a.usable()
	if err != nil {
		return nil, f, err
	}
	list := []signedIn{}
	for _, u := range f.users {
		if marks[u.Name] == "" || (u.UID != 0 && !hostadmin.Ordinary(u.UID)) {
			continue
		}
		acc := loginAccount{Name: u.Name, UID: u.UID, Groups: []string{}, Super: f.super(u)}
		for _, g := range f.groups {
			if f.in(u, g) {
				acc.Groups = append(acc.Groups, g.Name)
			}
		}
		list = append(list, signedIn{acc, marks[u.Name]})
	}
	return list, f, nil
}

func (a *Agent) loginAccount(name string) (signedIn, error) {
	list, _, err := a.loginAccounts()
	if err != nil {
		return signedIn{}, err
	}
	i := slices.IndexFunc(list, func(u signedIn) bool { return u.Name == name })
	if i < 0 {
		return signedIn{}, hostadmin.Fail(http.StatusNotFound, "noAccount")
	}
	return list[i], nil
}

// verifyLogin checks a password. Every refusal looks the same, so it tells a guesser nothing. An
// account is checked one password at a time, and after maxGuesses wrong ones each further wrong one
// takes wrongPause. Nobody is locked out: whoever knows the password only waits for their turn, and
// other accounts do not wait at all.
func (a *Agent) verifyLogin(r *http.Request) (any, error) {
	var body struct {
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if !a.Run.Has("unix_chkpwd") {
		return nil, hostadmin.Fail(http.StatusServiceUnavailable, "authUnavailable")
	}
	done, err := a.signIns.Take(r.Context(), body.User)
	if err != nil {
		return nil, hostadmin.Fail(http.StatusServiceUnavailable, "authUnavailable")
	}
	defer done()
	start := time.Now()
	// Read before the check: a password changed in between leaves the old mark, and the session ends.
	acc, err := a.loginAccount(body.User)
	if err != nil && hostadmin.AsError(err) == nil {
		return nil, err
	}
	// Checked to the end even if the caller hangs up, so that leaving early saves a guesser nothing.
	if err == nil && a.rightPassword(context.WithoutCancel(r.Context()), acc.Name, body.Password) {
		a.wrongMu.Lock()
		delete(a.wrong, acc.Name)
		a.wrongMu.Unlock()
		return acc, nil
	}
	if a.countWrong(body.User, err == nil) {
		time.Sleep(wrongPause - time.Since(start))
	}
	return nil, hostadmin.Fail(http.StatusUnauthorized, "wrongPassword")
}

const (
	wrongPause = 2 * time.Second
	maxWrong   = 4096 // names remembered; real accounts always are
	maxLogin   = 256  // no name on Linux is longer, so a longer one need not be remembered
)

// countWrong notes a wrong password for the name given and says whether to slow down. Names without
// an account count too, or their quicker answers would tell them apart.
func (a *Agent) countWrong(name string, exists bool) bool {
	a.wrongMu.Lock()
	defer a.wrongMu.Unlock()
	now := a.Now()
	maps.DeleteFunc(a.wrong, func(_ string, g guesses) bool { return !now.Before(g.until) })
	g := a.wrong[name]
	if exists || (len(name) <= maxLogin && len(a.wrong) < maxWrong) || g.count > 0 {
		a.wrong[name] = guesses{g.count + 1, now.Add(guessPause)}
	}
	return g.count >= maxGuesses
}

// rightPassword asks unix_chkpwd. name is one from the passwd file.
func (a *Agent) rightPassword(ctx context.Context, name, password string) bool {
	if password == "" || len(password) > 512 || strings.ContainsRune(password, 0) {
		return false
	}
	// The password goes on stdin, never on the command line, ended by a NUL as pam_unix sends it.
	_, err := a.run(ctx, 10*time.Second, password+"\x00", "wrongPassword", "unix_chkpwd", name, "nonull")
	return err == nil
}

// guesses counts wrong passwords given for one account.
type guesses struct {
	count int
	until time.Time // when they are forgotten
}

const maxGuesses, guessPause = 5, time.Minute

// confirmPrivileged guards an account in one of rootGroups: whoever can sign in as it is root, so a
// change that opens it needs its current password. The check is here because the panel may be the one
// asking on its own. The caller holds the lock.
func (a *Agent) confirmPrivileged(ctx context.Context, f accountsFile, u hostadmin.Account, password string) error {
	if !f.privileged(u) {
		return nil
	}
	shadow, err := os.ReadFile(a.Paths.Shadow)
	if err != nil {
		return err
	}
	g := a.guessed[u.Name]
	if !a.Now().Before(g.until) {
		g = guesses{}
	}
	switch {
	case !hostadmin.WithPassword(string(shadow))[u.Name]:
		return hostadmin.Fail(http.StatusForbidden, "sudoNoPassword")
	case password == "":
		return hostadmin.Fail(http.StatusForbidden, "sudoPassword")
	case !a.Run.Has("unix_chkpwd"):
		return hostadmin.Fail(http.StatusServiceUnavailable, "authUnavailable")
	case g.count >= maxGuesses:
		return hostadmin.Fail(http.StatusTooManyRequests, "sudoLocked")
	case !a.rightPassword(ctx, u.Name, password):
		a.guessed[u.Name] = guesses{g.count + 1, a.Now().Add(guessPause)}
		return hostadmin.Fail(http.StatusForbidden, "sudoWrongPassword")
	}
	delete(a.guessed, u.Name)
	return nil
}

func (a *Agent) lookupLogin(r *http.Request) (any, error) {
	return a.loginAccount(r.PathValue("name"))
}

// directory lists who could sign in and the groups they are in, for the panel's access list.
func (a *Agent) directory(r *http.Request) (any, error) {
	list, f, err := a.loginAccounts()
	if err != nil {
		return nil, err
	}
	users, groups := []loginAccount{}, []string{}
	for _, u := range list {
		users = append(users, u.loginAccount)
	}
	for _, g := range f.groups {
		if hostadmin.Ordinary(g.GID) || slices.ContainsFunc(users, func(u loginAccount) bool { return slices.Contains(u.Groups, g.Name) }) {
			groups = append(groups, g.Name)
		}
	}
	return map[string]any{"schemaVersion": 1, "users": users, "groups": groups}, nil
}
