package hostadmin

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// SSH login modes. "system" means the panel sets nothing for the user.
const (
	SSHSystem   = "system"
	SSHDeny     = "deny"
	SSHKey      = "key"
	SSHPassword = "password"
	SSHAny      = "any"  // key or password
	SSHBoth     = "both" // key, then password
)

var sshModes = []string{SSHSystem, SSHDeny, SSHKey, SSHPassword, SSHAny, SSHBoth}

func ValidSSHMode(mode string) bool { return slices.Contains(sshModes, mode) }

// sshSettings are the sshd keywords each mode sets inside its Match block.
type sshSettings struct {
	password, pubkey bool
	methods          string
}

var modeSettings = map[string]sshSettings{
	SSHKey:      {false, true, "publickey"},
	SSHPassword: {true, false, "password"},
	SSHAny:      {true, true, "publickey password"},
	SSHBoth:     {true, true, "publickey,password"},
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// SSHPolicy is everything the panel writes into sshd's drop-in file.
type SSHPolicy struct {
	Users   map[string]string // user name → mode other than system
	CA      string            // TrustedUserCAKeys file, empty before a CA exists
	Revoked string            // RevokedKeys file, set together with CA
}

// SSHDropIn renders /etc/ssh/sshd_config.d/10-owohost.conf. sshd keeps the first value it reads for
// most keywords and Debian includes this directory first, so these lines win over the main file.
// A Match block in an included file stays open after the file ends, so the last line closes it.
func (p SSHPolicy) SSHDropIn() string {
	var b strings.Builder
	b.WriteString("# Written by OwO! Host; edits here are replaced. Use the panel's accounts page.\n")
	if p.CA != "" {
		fmt.Fprintf(&b, "TrustedUserCAKeys %s\nRevokedKeys %s\n", p.CA, p.Revoked)
	}
	names := make([]string, 0, len(p.Users))
	for name := range p.Users {
		names = append(names, name)
	}
	slices.Sort(names)
	var denied []string
	for _, name := range names {
		if p.Users[name] == SSHDeny {
			denied = append(denied, name)
		}
	}
	if len(denied) > 0 {
		fmt.Fprintf(&b, "DenyUsers %s\n", strings.Join(denied, " "))
	}
	blocks := false
	for _, name := range names {
		s, ok := modeSettings[p.Users[name]]
		if !ok {
			continue
		}
		blocks = true
		fmt.Fprintf(&b, "\nMatch User %s\n\tPasswordAuthentication %s\n\tKbdInteractiveAuthentication no\n\tPubkeyAuthentication %s\n\tAuthenticationMethods %s\n",
			name, yes(s.password), yes(s.pubkey), s.methods)
	}
	if blocks {
		b.WriteString("\nMatch all\n")
	}
	return b.String()
}

// SSHEffective checks `sshd -T -C user=<name>` output against the mode, so a setting that an
// earlier Match in the main file overrides is noticed instead of silently ignored.
func SSHEffective(mode, output string) bool {
	s, ok := modeSettings[mode]
	if !ok {
		return true
	}
	got := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		got[key] = value
	}
	return got["passwordauthentication"] == yes(s.password) && got["pubkeyauthentication"] == yes(s.pubkey) &&
		got["authenticationmethods"] == s.methods
}

// IncludesDropIns says whether the main sshd_config reads /etc/ssh/sshd_config.d.
func IncludesDropIns(mainConfig string) bool {
	for _, line := range strings.Split(mainConfig, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && strings.EqualFold(f[0], "Include") && slices.ContainsFunc(f[1:], func(p string) bool {
			return p == "/etc/ssh/sshd_config.d/*.conf" || p == "sshd_config.d/*.conf"
		}) {
			return true
		}
	}
	return false
}

// Account is a line of /etc/passwd.
type Account struct {
	Name  string `json:"name"`
	UID   int    `json:"uid"`
	GID   int    `json:"gid"`
	Home  string `json:"home"`
	Shell string `json:"shell"`
}

// Group is a line of /etc/group.
type Group struct {
	Name    string   `json:"name"`
	GID     int      `json:"gid"`
	Members []string `json:"members"`
}

// ParsePasswd reads /etc/passwd. Lines it cannot read are skipped.
func ParsePasswd(text string) []Account {
	var list []Account
	for _, line := range strings.Split(text, "\n") {
		f := strings.Split(line, ":")
		if len(f) != 7 {
			continue
		}
		uid, err1 := strconv.Atoi(f[2])
		gid, err2 := strconv.Atoi(f[3])
		if err1 != nil || err2 != nil {
			continue
		}
		list = append(list, Account{Name: f[0], UID: uid, GID: gid, Home: f[5], Shell: f[6]})
	}
	return list
}

// ParseGroup reads /etc/group.
func ParseGroup(text string) []Group {
	var list []Group
	for _, line := range strings.Split(text, "\n") {
		f := strings.Split(line, ":")
		if len(f) != 4 {
			continue
		}
		gid, err := strconv.Atoi(f[2])
		if err != nil {
			continue
		}
		g := Group{Name: f[0], GID: gid, Members: []string{}}
		for _, m := range strings.Split(f[3], ",") {
			if m != "" {
				g.Members = append(g.Members, m)
			}
		}
		list = append(list, g)
	}
	return list
}

// WithPassword reads /etc/shadow and returns the users whose password field holds a usable hash.
// Empty, "*" and "!…" (locked) do not count.
func WithPassword(shadow string) map[string]bool {
	set := map[string]bool{}
	for _, line := range strings.Split(shadow, "\n") {
		f := strings.Split(line, ":")
		if len(f) >= 2 && f[1] != "" && f[1] != "*" && !strings.HasPrefix(f[1], "!") {
			set[f[0]] = true
		}
	}
	return set
}
