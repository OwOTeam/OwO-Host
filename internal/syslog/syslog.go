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
	list := []Entry{} // never null in JSON: the page lists it
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		var raw struct {
			Time     field `json:"__REALTIME_TIMESTAMP"`
			Priority field `json:"PRIORITY"`
			Ident    field `json:"SYSLOG_IDENTIFIER"`
			Unit     field `json:"_SYSTEMD_UNIT"`
			Message  field `json:"MESSAGE"`
		}
		if json.Unmarshal(sc.Bytes(), &raw) != nil {
			continue
		}
		us, _ := strconv.ParseInt(string(raw.Time), 10, 64)
		p, err := strconv.Atoi(string(raw.Priority))
		if err != nil {
			p = 6
		}
		source := raw.Ident
		if source == "" {
			source = raw.Unit
		}
		list = append(list, Entry{At: time.UnixMicro(us).UTC(), Priority: p, Source: string(source), Message: string(raw.Message)})
	}
	return list
}

// TooLong stands for a field journalctl leaves out because it is over 4096 bytes.
const TooLong = "(too long to show here; read it with journalctl)"

// field is a journal field. journalctl writes a string, null when it is too long, a number array of
// its bytes when it is not valid UTF-8, or an array of those when the entry has the field several
// times; the first one counts then.
type field string

func (f *field) UnmarshalJSON(raw []byte) error {
	var text *string
	if json.Unmarshal(raw, &text) == nil {
		if *f = TooLong; text != nil {
			*f = field(*text)
		}
		return nil
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil || len(items) == 0 {
		return nil // nothing readable: the rest of the entry still counts
	}
	b := make([]byte, 0, len(items))
	for _, item := range items {
		n, err := strconv.ParseUint(string(item), 10, 8)
		if err != nil {
			return f.UnmarshalJSON(items[0])
		}
		b = append(b, byte(n))
	}
	*f = field(strings.ToValidUTF8(string(b), "?"))
	return nil
}

// Connection is one SSH sign-in, from the accepted login to the disconnect, or a failed attempt
// (Failed, with Start and End both at the attempt). Start is nil when the login was before the
// period read; End is nil while the connection is still open.
type Connection struct {
	User   string     `json:"user"`
	IP     string     `json:"ip"`
	Method string     `json:"method,omitempty"` // publickey, password, keyboard-interactive
	Start  *time.Time `json:"start"`
	End    *time.Time `json:"end"`
	Failed bool       `json:"failed,omitempty"`
	// Shutdown is set when no end was logged because the host stopped; End is then the boot's
	// last log line.
	Shutdown bool `json:"shutdown,omitempty"`
}

// SSHReport counts and ranks the attempts of a period.
type SSHReport struct {
	Connections []Connection `json:"connections"` // most recent first
	Accepted    int          `json:"accepted"`
	Failed      int          `json:"failed"`
	TopIPs      []IPAttempt  `json:"topIps"` // sources with the most failures
}

type IPAttempt struct {
	IP       string    `json:"ip"`
	Failed   int       `json:"failed"`
	Accepted int       `json:"accepted"`
	Last     time.Time `json:"last"`
}

// The user name is whatever the client sent, spaces included, such as "x from 8.8.8.8 port 22". So
// the lines are read to their end, where sshd itself writes the address.
var (
	sshAccepted     = regexp.MustCompile(`^Accepted (\S+) for (.*) from (\S+) port (\d+)(?: ssh2(?:: .*)?)?$`)
	sshFailed       = regexp.MustCompile(`^Failed (\S+) for (?:invalid user )?(.*) from (\S+) port \d+(?: ssh2(?:: .*)?)?$`)
	sshInvalid      = regexp.MustCompile(`^Invalid user (.*) from (\S+) port \d+$`)
	sshDisconnected = regexp.MustCompile(`^Disconnected from user (.*) (\S+) port (\d+)$`)
)

// SSH pairs sshd's logins with their disconnects (same address and port) and keeps the failed
// attempts. "Invalid user" followed by a failed password for it within a minute is one attempt.
func SSH(entries []Entry) SSHReport {
	r := SSHReport{Connections: []Connection{}, TopIPs: []IPAttempt{}}
	byIP := map[string]*IPAttempt{}
	source := func(ip string, at time.Time) *IPAttempt {
		a := byIP[ip]
		if a == nil {
			a = &IPAttempt{IP: ip}
			byIP[ip] = a
		}
		a.Last = at
		return a
	}
	open := map[string]int{}    // ip:port → index in Connections
	invalid := map[string]int{} // ip → index of an "Invalid user" attempt that a failure may repeat
	for _, e := range entries {
		at := e.At
		if m := sshAccepted.FindStringSubmatch(e.Message); m != nil {
			r.Connections = append(r.Connections, Connection{Method: m[1], User: m[2], IP: m[3], Start: &at})
			open[m[3]+":"+m[4]] = len(r.Connections) - 1
			r.Accepted++
			source(m[3], at).Accepted++
		} else if m := sshDisconnected.FindStringSubmatch(e.Message); m != nil {
			if i, ok := open[m[2]+":"+m[3]]; ok {
				r.Connections[i].End = &at
				delete(open, m[2]+":"+m[3])
			} else {
				r.Connections = append(r.Connections, Connection{User: m[1], IP: m[2], End: &at})
			}
		} else if m := sshInvalid.FindStringSubmatch(e.Message); m != nil {
			r.Connections = append(r.Connections, Connection{User: m[1], IP: m[2], Start: &at, End: &at, Failed: true})
			invalid[m[2]] = len(r.Connections) - 1
			r.Failed++
			source(m[2], at).Failed++
		} else if m := sshFailed.FindStringSubmatch(e.Message); m != nil {
			if i, ok := invalid[m[3]]; ok && r.Connections[i].User == m[2] && at.Sub(*r.Connections[i].Start) <= time.Minute {
				r.Connections[i].Method = m[1] // the same attempt: now the method is known
				delete(invalid, m[3])
				continue
			}
			r.Connections = append(r.Connections, Connection{Method: m[1], User: m[2], IP: m[3], Start: &at, End: &at, Failed: true})
			r.Failed++
			source(m[3], at).Failed++
		}
	}
	slices.Reverse(r.Connections)
	for _, ip := range byIP {
		if ip.Failed > 0 {
			r.TopIPs = append(r.TopIPs, *ip)
		}
	}
	slices.SortFunc(r.TopIPs, func(a, b IPAttempt) int { return b.Failed - a.Failed })
	r.TopIPs = r.TopIPs[:min(len(r.TopIPs), 10)]
	r.Connections = r.Connections[:min(len(r.Connections), MaxEntries)]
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
	// RetryOK is set on a wrong password that the same command then got past.
	RetryOK bool `json:"retryOk,omitempty"`
}

// retryWindow is how long after a wrong password sudo's own line for that command can come.
const retryWindow = 2 * time.Minute

var (
	sudoRun  = regexp.MustCompile(`^\s*(\S+) : (?:(.*?) ; )?TTY=\S+ ; PWD=.* ; USER=(\S+) ;(?: .*;)? COMMAND=(.*)$`)
	sudoFail = regexp.MustCompile(`^pam_unix\(sudo:auth\): authentication failure;.* user=(\S+)`)
)

// Sudo reads sudo's journal entries, newest first. PAM's "authentication failure" names no
// command; sudo's own line for the same user soon after does, whether the retry worked or sudo
// gave up ("3 incorrect password attempts"), so the failure takes its command from there.
func Sudo(entries []Entry) []SudoEvent {
	list := []SudoEvent{}
	var waiting []int // wrong passwords still without a command
	for _, e := range entries {
		if m := sudoRun.FindStringSubmatch(e.Message); m != nil {
			// "3 incorrect password attempts" and "user NOT in sudoers" come before TTY=.
			ev := SudoEvent{At: e.At, User: m[1], As: m[3], Command: m[4], Denied: m[2] != "", Reason: m[2]}
			gaveUp := strings.Contains(ev.Reason, "incorrect password")
			for _, i := range waiting {
				if f := &list[i]; f.User == ev.User && f.Command == "" && ev.At.Sub(f.At) <= retryWindow {
					f.Command, f.As, f.RetryOK = ev.Command, ev.As, !ev.Denied
				}
			}
			waiting = waiting[:0]
			// sudo's own summary repeats the failures already listed; keep it only when alone.
			if !gaveUp || !slices.ContainsFunc(list, func(f SudoEvent) bool {
				return f.User == ev.User && f.Command == ev.Command && f.Denied && ev.At.Sub(f.At) <= retryWindow
			}) {
				list = append(list, ev)
			}
		} else if m := sudoFail.FindStringSubmatch(e.Message); m != nil {
			list = append(list, SudoEvent{At: e.At, User: m[1], Denied: true, Reason: "wrong password"})
			waiting = append(waiting, len(list)-1)
		}
	}
	slices.Reverse(list)
	return list[:min(len(list), MaxEntries)]
}

// Span is one login session from systemd-logind (console, SSH or desktop), start to end. Start is
// nil when it began before the period read; End is nil while it is still open.
type Span struct {
	ID       string     `json:"id"`
	User     string     `json:"user"`
	Start    *time.Time `json:"start"`
	End      *time.Time `json:"end"`
	Shutdown bool       `json:"shutdown,omitempty"` // as on Connection
}

var (
	sessionNew     = regexp.MustCompile(`^New session '?(\S+?)'? of user '?(\S+?)'?\.?$`)
	sessionRemoved = regexp.MustCompile(`^Removed session '?(\S+?)'?\.?$`)
)

// Sessions pairs logind's starts and ends into spans, the most recent start first.
func Sessions(entries []Entry) []Span {
	list := []Span{}
	open := map[string]int{} // session id → index in list
	for _, e := range entries {
		at := e.At
		if m := sessionNew.FindStringSubmatch(e.Message); m != nil {
			list = append(list, Span{ID: m[1], User: m[2], Start: &at})
			open[m[1]] = len(list) - 1
		} else if m := sessionRemoved.FindStringSubmatch(e.Message); m != nil {
			if i, ok := open[m[1]]; ok {
				list[i].End = &at
				delete(open, m[1])
			} else {
				list = append(list, Span{ID: m[1], End: &at})
			}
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

// endAtShutdown ends what a reboot cut off: something still "open" that began during an earlier
// boot ended when that boot did, at its last log line. Only the running boot can hold open ones.
func endAtShutdown(boots []Boot, start, end **time.Time, shutdown *bool) {
	if *start == nil || *end != nil {
		return
	}
	for _, b := range boots {
		if b.Index != 0 && !(*start).Before(b.First) && !(*start).After(b.Last) {
			last := b.Last
			*end, *shutdown = &last, true
			return
		}
	}
}

// EndConnectionsAtShutdown applies endAtShutdown to SSH connections.
func EndConnectionsAtShutdown(r *SSHReport, boots []Boot) {
	for i := range r.Connections {
		c := &r.Connections[i]
		endAtShutdown(boots, &c.Start, &c.End, &c.Shutdown)
	}
}

// EndSpansAtShutdown applies endAtShutdown to login sessions.
func EndSpansAtShutdown(spans []Span, boots []Boot) {
	for i := range spans {
		s := &spans[i]
		endAtShutdown(boots, &s.Start, &s.End, &s.Shutdown)
	}
}
