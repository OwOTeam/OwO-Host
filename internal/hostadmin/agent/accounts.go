package agent

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"owohost/internal/hostadmin"
)

type userView struct {
	hostadmin.Account
	Groups      []string `json:"groups"`
	HasPassword bool     `json:"hasPassword"`
	SSH         string   `json:"ssh"`
	Keys        *int     `json:"keys"`       // lines in authorized_keys; null when it cannot be read
	Self        bool     `json:"self"`       // the panel's own user: only its password and keys change
	Sudo        bool     `json:"sudo"`       // can use sudo
	Privileged  bool     `json:"privileged"` // in a group as good as root, sudo included: changes need its current password
}

// sshState is the panel's record of each user's login mode; the drop-in file is written from it.
type sshState struct {
	Users map[string]string `json:"users"`
}

type accountsFile struct {
	users  []hostadmin.Account
	groups []hostadmin.Group
}

func (a *Agent) readAccounts() (accountsFile, error) {
	passwd, err := os.ReadFile(a.Paths.Passwd)
	if err != nil {
		return accountsFile{}, err
	}
	group, err := os.ReadFile(a.Paths.Group)
	if err != nil {
		return accountsFile{}, err
	}
	return accountsFile{hostadmin.ParsePasswd(string(passwd)), hostadmin.ParseGroup(string(group))}, nil
}

func (f accountsFile) user(name string) (hostadmin.Account, bool) {
	i := slices.IndexFunc(f.users, func(u hostadmin.Account) bool { return u.Name == name })
	if i < 0 {
		return hostadmin.Account{}, false
	}
	return f.users[i], true
}

func (f accountsFile) group(name string) (hostadmin.Group, bool) {
	i := slices.IndexFunc(f.groups, func(g hostadmin.Group) bool { return g.Name == name })
	if i < 0 {
		return hostadmin.Group{}, false
	}
	return f.groups[i], true
}

// ordinaryUser returns the user if it is an ordinary account, not root or a system user. The name
// may be one useradd would no longer make, such as john.doe.
func ordinaryUser(f accountsFile, name string) (hostadmin.Account, error) {
	u, ok := f.user(name)
	if !hostadmin.ExistingAccount(name) || !ok {
		return u, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	if !hostadmin.Ordinary(u.UID) {
		return u, hostadmin.Fail(http.StatusForbidden, "protected")
	}
	return u, nil
}

// changeableUser also refuses the panel's own user, so the panel cannot delete it or lock it out.
// Its password and keys may still change: neither locks the panel out.
func (a *Agent) changeableUser(f accountsFile, name string) (hostadmin.Account, error) {
	u, err := ordinaryUser(f, name)
	if err == nil && u.Name == a.Self {
		return u, hostadmin.Fail(http.StatusForbidden, "protected")
	}
	return u, err
}

// managedGroup is an ordinary group. One of rootGroups is not, even with an ordinary number: what
// gives it its power goes by the name.
func managedGroup(g hostadmin.Group) bool {
	return hostadmin.Ordinary(g.GID) && !slices.Contains(rootGroups, g.Name)
}

func changeableGroup(f accountsFile, name string) (hostadmin.Group, error) {
	g, ok := f.group(name)
	if !hostadmin.ExistingAccount(name) || !ok {
		return g, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	if !managedGroup(g) {
		return g, hostadmin.Fail(http.StatusForbidden, "protected")
	}
	return g, nil
}

func (a *Agent) loadSSH() (sshState, error) {
	s := sshState{Users: map[string]string{}}
	return s, a.loadJSON("ssh.json", &s)
}

func (a *Agent) accounts(r *http.Request) (any, error) {
	f, err := a.readAccounts()
	if err != nil {
		return nil, err
	}
	shadow, _ := os.ReadFile(a.Paths.Shadow)
	withPassword := hostadmin.WithPassword(string(shadow))
	ssh, err := a.loadSSH()
	if err != nil {
		return nil, err
	}
	users := []userView{}
	for _, u := range f.users {
		if !hostadmin.Ordinary(u.UID) {
			continue
		}
		v := userView{Account: u, Groups: []string{}, HasPassword: withPassword[u.Name], SSH: hostadmin.SSHSystem, Self: u.Name == a.Self, Sudo: len(f.sudoGroups(u)) > 0, Privileged: f.privileged(u)}
		if mode, ok := ssh.Users[u.Name]; ok {
			v.SSH = mode
		}
		if text, err := a.readKeys(r.Context(), u); err == nil {
			if keys, err := parseKeys(text); err == nil {
				n := len(keys)
				v.Keys = &n
			}
		}
		for _, g := range f.groups {
			if f.in(u, g) {
				v.Groups = append(v.Groups, g.Name)
			}
		}
		users = append(users, v)
	}
	groups := []hostadmin.Group{}
	for _, g := range f.groups {
		if managedGroup(g) {
			groups = append(groups, g)
		}
	}
	main, _ := os.ReadFile(a.Paths.SSHDConfig)
	sshd := map[string]bool{"installed": a.Run.Has("sshd"), "includes": hostadmin.IncludesDropIns(string(main))}
	return map[string]any{"users": users, "groups": groups, "sshd": sshd}, nil
}

func (a *Agent) createUser(r *http.Request) (any, error) {
	var body struct {
		Name, Password, SSH string
		Groups              []string
		KeepHome            bool // the administrator knows of the folder an earlier user left
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if body.SSH == "" {
		body.SSH = hostadmin.SSHSystem
	}
	f, err := a.readAccounts()
	if err != nil {
		return nil, err
	}
	switch {
	case !hostadmin.ValidAccount(body.Name):
		return nil, hostadmin.Fail(http.StatusBadRequest, "name")
	// Its own group would be one of these, or a group still lists a deleted user of this name.
	case slices.Contains(rootGroups, body.Name), f.privileged(hostadmin.Account{Name: body.Name, GID: -1}):
		return nil, hostadmin.Fail(http.StatusForbidden, "protected")
	case body.Password != "" && !hostadmin.ValidSecret(body.Password):
		return nil, hostadmin.Fail(http.StatusBadRequest, "password")
	case !hostadmin.ValidSSHMode(body.SSH):
		return nil, hostadmin.Fail(http.StatusBadRequest, "ssh")
	}
	// useradd --user-group also makes a group of the same name.
	if _, ok := f.user(body.Name); ok {
		return nil, hostadmin.Fail(http.StatusConflict, "exists")
	}
	if _, ok := f.group(body.Name); ok {
		return nil, hostadmin.Fail(http.StatusConflict, "exists")
	}
	for _, g := range body.Groups {
		if _, err := changeableGroup(f, g); err != nil {
			return nil, hostadmin.Fail(http.StatusBadRequest, "group")
		}
	}
	// useradd takes over a folder that is there, with the public keys an earlier user of this name
	// may have left in it. They would open the new account.
	if _, err := os.Lstat(filepath.Join(a.Paths.Home, body.Name)); err == nil && !body.KeepHome {
		return nil, hostadmin.Fail(http.StatusConflict, "homeExists")
	}
	args := []string{"--create-home", "--user-group", "--shell", "/bin/bash"}
	if len(body.Groups) > 0 {
		args = append(args, "--groups", strings.Join(body.Groups, ","))
	}
	if _, err := a.run(r.Context(), time.Minute, "", "commandFailed", "useradd", append(args, body.Name)...); err != nil {
		return nil, err
	}
	if body.Password != "" {
		// The password goes in on standard input, never as an argument other users could see.
		if _, err := a.run(r.Context(), time.Minute, body.Name+":"+body.Password+"\n", "commandFailed", "chpasswd"); err != nil {
			a.Run.Run(context.WithoutCancel(r.Context()), "", "userdel", "--remove", body.Name)
			return nil, err
		}
	}
	if body.SSH != hostadmin.SSHSystem {
		if err := a.changeSSH(r.Context(), body.Name, body.SSH); err != nil {
			e := hostadmin.AsError(err)
			if e == nil {
				return nil, err
			}
			// The user exists now; say so instead of reporting the whole thing as failed.
			return nil, &hostadmin.Error{Status: e.Status, Code: "sshFailed", Detail: strings.TrimSpace(e.Code + " " + e.Detail)}
		}
	}
	return map[string]string{"name": body.Name}, nil
}

func (a *Agent) deleteUser(r *http.Request) (any, error) {
	var body struct {
		RemoveHome bool
		Current    string
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	f, err := a.readAccounts()
	if err != nil {
		return nil, err
	}
	u, err := a.changeableUser(f, r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	if err := a.confirmPrivileged(r.Context(), f, u, body.Current); err != nil {
		return nil, err
	}
	args := []string{u.Name}
	if body.RemoveHome {
		args = []string{"--remove", u.Name}
	}
	if out, err := a.run(r.Context(), time.Minute, "", "commandFailed", "userdel", args...); err != nil {
		if strings.Contains(out, "currently used by process") {
			return nil, hostadmin.Fail(http.StatusConflict, "busy")
		}
		return nil, err
	}
	// A later user of the same name must not inherit the old one's certificates or login mode.
	if err := a.revokeUser(u.Name); err != nil {
		return nil, err
	}
	ssh, err := a.loadSSH()
	if err != nil {
		return nil, err
	}
	if _, ok := ssh.Users[u.Name]; ok {
		if err := a.changeSSH(r.Context(), u.Name, hostadmin.SSHSystem); err != nil {
			return nil, err
		}
	}
	return map[string]string{"name": u.Name}, nil
}

func (a *Agent) setSSH(r *http.Request) (any, error) {
	var body struct{ Mode, Current string }
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if !hostadmin.ValidSSHMode(body.Mode) {
		return nil, hostadmin.Fail(http.StatusBadRequest, "ssh")
	}
	f, err := a.readAccounts()
	if err != nil {
		return nil, err
	}
	u, err := a.changeableUser(f, r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	if err := a.confirmPrivileged(r.Context(), f, u, body.Current); err != nil {
		return nil, err
	}
	return map[string]string{"name": u.Name}, a.changeSSH(r.Context(), u.Name, body.Mode)
}

// changeSSH sets one user's mode and rewrites sshd's drop-in from the whole record.
func (a *Agent) changeSSH(ctx context.Context, user, mode string) error {
	s, err := a.loadSSH()
	if err != nil {
		return err
	}
	if mode == hostadmin.SSHSystem {
		delete(s.Users, user)
	} else {
		s.Users[user] = mode
	}
	if err := a.writeSSHD(ctx, s); err != nil {
		return err
	}
	return a.saveJSON("ssh.json", s)
}

// writeSSHD installs the drop-in only if sshd accepts it and each user ends up with the mode
// asked for; otherwise the previous file comes back. Then sshd reloads, which keeps open sessions.
func (a *Agent) writeSSHD(ctx context.Context, s sshState) error {
	if !a.Run.Has("sshd") {
		return hostadmin.Fail(http.StatusConflict, "sshdMissing")
	}
	main, err := os.ReadFile(a.Paths.SSHDConfig)
	if err != nil || !hostadmin.IncludesDropIns(string(main)) {
		return hostadmin.Fail(http.StatusConflict, "includeMissing")
	}
	policy := hostadmin.SSHPolicy{Users: s.Users}
	if _, err := os.Stat(a.Paths.CAPublic); err == nil {
		policy.CA, policy.Revoked = a.Paths.CAPublic, a.Paths.Revoked
		// sshd refuses every key when the RevokedKeys file is missing.
		if err := a.writeRevoked(); err != nil {
			return err
		}
	}
	previous, readErr := os.ReadFile(a.Paths.DropIn)
	restore := func() {
		if readErr == nil {
			writeFile(a.Paths.DropIn, previous, 0o644)
		} else {
			os.Remove(a.Paths.DropIn)
		}
	}
	if err := writeFile(a.Paths.DropIn, []byte(policy.SSHDropIn()), 0o644); err != nil {
		return err
	}
	if _, err := a.run(ctx, 30*time.Second, "", "sshdInvalid", "sshd", "-t"); err != nil {
		restore()
		return err
	}
	for user, mode := range s.Users {
		out, err := a.run(ctx, 30*time.Second, "", "sshdInvalid", "sshd", "-T", "-C", "user="+user+",host=localhost,addr=127.0.0.1")
		if err != nil {
			restore()
			return err
		}
		if !hostadmin.SSHEffective(mode, out) {
			restore()
			return &hostadmin.Error{Status: http.StatusConflict, Code: "overridden", Detail: user}
		}
	}
	// Debian names the unit ssh, others sshd. try-reload-or-restart does nothing when it is stopped.
	var last error
	for _, unit := range []string{"ssh", "sshd"} {
		if _, last = a.run(ctx, 30*time.Second, "", "reloadFailed", "systemctl", "try-reload-or-restart", unit); last == nil {
			return nil
		}
	}
	return last
}

func (a *Agent) createGroup(r *http.Request) (any, error) {
	var body struct{ Name string }
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if !hostadmin.ValidAccount(body.Name) {
		return nil, hostadmin.Fail(http.StatusBadRequest, "name")
	}
	if slices.Contains(rootGroups, body.Name) {
		return nil, hostadmin.Fail(http.StatusForbidden, "protected")
	}
	f, err := a.readAccounts()
	if err != nil {
		return nil, err
	}
	if _, ok := f.group(body.Name); ok {
		return nil, hostadmin.Fail(http.StatusConflict, "exists")
	}
	if _, err := a.run(r.Context(), time.Minute, "", "commandFailed", "groupadd", body.Name); err != nil {
		return nil, err
	}
	return map[string]string{"name": body.Name}, nil
}

func (a *Agent) deleteGroup(r *http.Request) (any, error) {
	f, err := a.readAccounts()
	if err != nil {
		return nil, err
	}
	g, err := changeableGroup(f, r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(f.users, func(u hostadmin.Account) bool { return u.GID == g.GID }) {
		return nil, hostadmin.Fail(http.StatusConflict, "primaryGroup")
	}
	if _, err := a.run(r.Context(), time.Minute, "", "commandFailed", "groupdel", g.Name); err != nil {
		return nil, err
	}
	return map[string]string{"name": g.Name}, nil
}

func (a *Agent) setMember(r *http.Request) (any, error) {
	var body struct {
		User   string
		Member bool
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	f, err := a.readAccounts()
	if err != nil {
		return nil, err
	}
	g, err := changeableGroup(f, r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	u, err := a.changeableUser(f, body.User)
	if err != nil {
		return nil, err
	}
	if u.GID == g.GID {
		return nil, hostadmin.Fail(http.StatusConflict, "primaryGroup")
	}
	if slices.Contains(g.Members, u.Name) == body.Member {
		return map[string]string{"name": g.Name}, nil // already so
	}
	flag := "--delete"
	if body.Member {
		flag = "--add"
	}
	if _, err := a.run(r.Context(), time.Minute, "", "commandFailed", "gpasswd", flag, u.Name, g.Name); err != nil {
		return nil, err
	}
	return map[string]string{"name": g.Name}, nil
}
