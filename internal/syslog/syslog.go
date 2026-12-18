// Package syslog turns the host's logs into records for the logs page: SSH sign-ins, sudo,
// sessions, the system journal, package changes and boots. It only parses; the privileged helper
// runs journalctl and reads the files.
package syslog

import (
	"bufio"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Ranges are the time spans offered, as journalctl --since values.
var Ranges = map[string]string{"1h": "-1h", "24h": "-24h", "7d": "-7d", "30d": "-30d"}

// MaxEntries bounds every answer.
const MaxEntries = 1000

// Entry is one journal line.
type Entry struct {
	At       time.Time `json:"at"`
	Priority int       `json:"priority"` // 0 emergency … 7 debug
	Source   string    `json:"source"`   // unit, or syslog identifier
	Message  string    `json:"message"`
}

// ParseJournal reads journalctl -o json output, one object per line, newest last.
func ParseJournal(out string) []Entry {
	var list []Entry
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		var raw struct {
			Time     string          `json:"__REALTIME_TIMESTAMP"`
			Priority string          `json:"PRIORITY"`
			Ident    string          `json:"SYSLOG_IDENTIFIER"`
			Unit     string          `json:"_SYSTEMD_UNIT"`
			Message  json.RawMessage `json:"MESSAGE"`
		}
		if json.Unmarshal(sc.Bytes(), &raw) != nil {
			continue
		}
		us, _ := strconv.ParseInt(raw.Time, 10, 64)
		p, err := strconv.Atoi(raw.Priority)
		if err != nil {
			p = 6
		}
		source := raw.Ident
		if source == "" {
			source = raw.Unit
		}
		list = append(list, Entry{At: time.UnixMicro(us).UTC(), Priority: p, Source: source, Message: message(raw.Message)})
	}
	return list
}

// message is a string, or bytes as a number array when it is not valid UTF-8.
func message(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var b []byte
	var ints []int
	if json.Unmarshal(raw, &ints) == nil {
		for _, i := range ints {
			b = append(b, byte(i))
		}
	}
	return strings.ToValidUTF8(string(b), "?")
}

// SSHEvent is one sign-in attempt or session end.
type SSHEvent struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"` // accepted, failed, invalidUser, closed, disconnected
	User   string    `json:"user"`
	IP     string    `json:"ip"`
	Method string    `json:"method,omitempty"` // publickey, password, keyboard-interactive
}

// SSHReport counts and ranks the attempts of a period.
type SSHReport struct {
	Events   []SSHEvent  `json:"events"` // newest first
	Accepted int         `json:"accepted"`
	Failed   int         `json:"failed"`
	TopIPs   []IPAttempt `json:"topIps"` // sources with the most failures
}

type IPAttempt struct {
	IP       string    `json:"ip"`
	Failed   int       `json:"failed"`
	Accepted int       `json:"accepted"`
	Last     time.Time `json:"last"`
}

var sshLines = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"accepted", regexp.MustCompile(`^Accepted (\S+) for (\S+) from (\S+) port \d+`)},
	{"failed", regexp.MustCompile(`^Failed (\S+) for (?:invalid user )?(\S+) from (\S+) port \d+`)},
	{"invalidUser", regexp.MustCompile(`^Invalid user (\S*) from (\S+) port \d+`)},
	{"closed", regexp.MustCompile(`^Connection closed by (?:authenticating|invalid) user (\S*) (\S+) port \d+ \[preauth\]`)},
	{"disconnected", regexp.MustCompile(`^Disconnected from user (\S+) (\S+) port \d+`)},
}

// SSH picks the sign-in lines out of sshd's journal entries.
func SSH(entries []Entry) SSHReport {
	r := SSHReport{Events: []SSHEvent{}, TopIPs: []IPAttempt{}}
	byIP := map[string]*IPAttempt{}
	for _, e := range entries {
		for _, l := range sshLines {
			m := l.re.FindStringSubmatch(e.Message)
			if m == nil {
				continue
			}
			ev := SSHEvent{At: e.At, Kind: l.kind}
			switch l.kind {
			case "accepted", "failed":
				ev.Method, ev.User, ev.IP = m[1], m[2], m[3]
			default:
				ev.User, ev.IP = m[1], m[2]
			}
			r.Events = append(r.Events, ev)
			ip := byIP[ev.IP]
			if ip == nil {
				ip = &IPAttempt{IP: ev.IP}
				byIP[ev.IP] = ip
			}
			switch l.kind {
			case "accepted":
				r.Accepted++
				ip.Accepted++
			case "failed", "invalidUser":
				r.Failed++
				ip.Failed++
			}
			ip.Last = e.At
			break
		}
	}
	slices.Reverse(r.Events)
	for _, ip := range byIP {
		if ip.Failed > 0 {
			r.TopIPs = append(r.TopIPs, *ip)
		}
	}
	slices.SortFunc(r.TopIPs, func(a, b IPAttempt) int { return b.Failed - a.Failed })
	r.TopIPs = r.TopIPs[:min(len(r.TopIPs), 10)]
	r.Events = r.Events[:min(len(r.Events), MaxEntries)]
	return r
}

// SudoEvent is one command run through sudo, or a refusal.
type SudoEvent struct {
	At      time.Time `json:"at"`
	User    string    `json:"user"`
	As      string    `json:"as,omitempty"`
	Command string    `json:"command,omitempty"`
	Denied  bool      `json:"denied"`
	Reason  string    `json:"reason,omitempty"`
}

var (
	sudoRun  = regexp.MustCompile(`^\s*(\S+) : (?:(.*?) ; )?TTY=\S+ ; PWD=.* ; USER=(\S+) ;(?: .*;)? COMMAND=(.*)$`)
	sudoFail = regexp.MustCompile(`^pam_unix\(sudo:auth\): authentication failure;.* user=(\S+)`)
)

// Sudo reads sudo's journal entries, newest first.
func Sudo(entries []Entry) []SudoEvent {
	list := []SudoEvent{}
	for _, e := range entries {
		if m := sudoRun.FindStringSubmatch(e.Message); m != nil {
			// "3 incorrect password attempts" and "user NOT in sudoers" come before TTY=.
			list = append(list, SudoEvent{At: e.At, User: m[1], As: m[3], Command: m[4], Denied: m[2] != "", Reason: m[2]})
		} else if m := sudoFail.FindStringSubmatch(e.Message); m != nil {
			list = append(list, SudoEvent{At: e.At, User: m[1], Denied: true, Reason: "authentication failure"})
		}
	}
	slices.Reverse(list)
	return list[:min(len(list), MaxEntries)]
}

// Session is a login session from systemd-logind: console, SSH or the desktop.
type Session struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"` // new or removed
	ID   string    `json:"id"`
	User string    `json:"user,omitempty"`
}

var (
	sessionNew     = regexp.MustCompile(`^New session '?(\S+?)'? of user '?(\S+?)'?\.?$`)
	sessionRemoved = regexp.MustCompile(`^Removed session '?(\S+?)'?\.?$`)
)

// Sessions reads systemd-logind's entries, newest first; a removal names the user of its start.
func Sessions(entries []Entry) []Session {
	list := []Session{}
	users := map[string]string{}
	for _, e := range entries {
		if m := sessionNew.FindStringSubmatch(e.Message); m != nil {
			users[m[1]] = m[2]
			list = append(list, Session{At: e.At, Kind: "new", ID: m[1], User: m[2]})
		} else if m := sessionRemoved.FindStringSubmatch(e.Message); m != nil {
			list = append(list, Session{At: e.At, Kind: "removed", ID: m[1], User: users[m[1]]})
		}
	}
	slices.Reverse(list)
	return list[:min(len(list), MaxEntries)]
}

// PackageChange is one apt run from /var/log/apt/history.log.
type PackageChange struct {
	At          time.Time `json:"at"`
	Command     string    `json:"command"`
	RequestedBy string    `json:"requestedBy,omitempty"`
	Install     []string  `json:"install"`
	Upgrade     []string  `json:"upgrade"`
	Remove      []string  `json:"remove"`
}

var pkgName = regexp.MustCompile(`([^\s,()]+:[a-z0-9]+) \(([^)]*)\)`)

// Packages reads apt's history, newest first. Times are the host's local time.
func Packages(history string, zone *time.Location) []PackageChange {
	list := []PackageChange{}
	var cur *PackageChange
	for _, line := range strings.Split(history, "\n") {
		key, value, ok := strings.Cut(line, ": ")
		switch {
		case !ok:
			continue
		case key == "Start-Date":
			at, _ := time.ParseInLocation("2006-01-02  15:04:05", value, zone)
			list = append(list, PackageChange{At: at.UTC(), Install: []string{}, Upgrade: []string{}, Remove: []string{}})
			cur = &list[len(list)-1]
		case cur == nil:
		case key == "Commandline":
			cur.Command = value
		case key == "Requested-By":
			cur.RequestedBy = value
		case key == "Install", key == "Upgrade", key == "Remove", key == "Purge":
			var names []string
			for _, m := range pkgName.FindAllStringSubmatch(value, -1) {
				names = append(names, strings.SplitN(m[1], ":", 2)[0]+" "+lastVersion(m[2]))
			}
			switch key {
			case "Install":
				cur.Install = append(cur.Install, names...)
			case "Upgrade":
				cur.Upgrade = append(cur.Upgrade, names...)
			default:
				cur.Remove = append(cur.Remove, names...)
			}
		}
	}
	slices.Reverse(list)
	return list[:min(len(list), MaxEntries)]
}

// lastVersion keeps the new version of "old, new" and drops ", automatic".
func lastVersion(v string) string {
	parts := strings.Split(v, ", ")
	parts = slices.DeleteFunc(parts, func(p string) bool { return p == "automatic" })
	if len(parts) == 0 {
		return ""
	}
	return parts[len(parts)-1]
}

// Boot is one start of the host.
type Boot struct {
	Index int       `json:"index"` // 0 is the running boot
	First time.Time `json:"first"`
	Last  time.Time `json:"last"`
}

// Boots reads journalctl --list-boots -o json, newest first.
func Boots(out string) []Boot {
	var raw []struct {
		Index int   `json:"index"`
		First int64 `json:"first_entry"`
		Last  int64 `json:"last_entry"`
	}
	if json.Unmarshal([]byte(out), &raw) != nil {
		return []Boot{}
	}
	list := make([]Boot, 0, len(raw))
	for _, b := range raw {
		list = append(list, Boot{Index: b.Index, First: time.UnixMicro(b.First).UTC(), Last: time.UnixMicro(b.Last).UTC()})
	}
	slices.Reverse(list)
	return list
}
