// Package sysevents turns the system log's errors into a short list: the same message from the same
// program is one line with a count, so a service that fails every few seconds does not bury the rest.
package sysevents

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Days is how far back the log is read.
const Days = 7

const (
	maxGroups  = 100
	maxMessage = 400
)

// Event is one kind of error. Level is "critical" or "error".
type Event struct {
	Level   string    `json:"level"`
	Source  string    `json:"source"`
	Message string    `json:"message"` // the newest one
	Count   int       `json:"count"`
	First   time.Time `json:"first"`
	Last    time.Time `json:"last"`
}

// Report is what the page shows.
type Report struct {
	Days   int     `json:"days"`
	Events []Event `json:"events"`
	// Unclean lists starts after the machine went down without shutting down: power loss, a crash
	// or a held power button.
	Unclean []time.Time `json:"unclean"`
	// Since is set when there were more entries than were read; older ones are missing.
	Since *time.Time `json:"since,omitempty"`
}

type entry struct {
	id, level, source, message string
	at                         time.Time
}

// JournalQueries are the journalctl arguments to run. Critical and kernel errors have their own
// queries, because one noisy service can fill the general one.
var JournalQueries = [][]string{journal("2000", "-p", "2"), journal("2000", "-k", "-p", "3"), journal(strconv.Itoa(journalLimit), "-p", "3")}

const journalLimit = 20000

// UncleanQuery finds journald's remark on a log that was not closed. It is read a month back.
var UncleanQuery = []string{"-o", "json", "--no-pager", "-t", "systemd-journald", "--since=-30d", "-g", "uncleanly shut down", "--output-fields=MESSAGE"}

func journal(limit string, filter ...string) []string {
	return append([]string{"-o", "json", "--no-pager", "--since=-" + strconv.Itoa(Days) + "d", "-n", limit,
		"--output-fields=MESSAGE,PRIORITY,SYSLOG_IDENTIFIER,_SYSTEMD_UNIT,UNIT,_TRANSPORT"}, filter...)
}

type journalLine struct {
	Cursor     string          `json:"__CURSOR"`
	Time       string          `json:"__REALTIME_TIMESTAMP"`
	Boot       string          `json:"_BOOT_ID"`
	Priority   string          `json:"PRIORITY"`
	Identifier string          `json:"SYSLOG_IDENTIFIER"`
	Unit       string          `json:"UNIT"`
	From       string          `json:"_SYSTEMD_UNIT"`
	Transport  string          `json:"_TRANSPORT"`
	Message    json.RawMessage `json:"MESSAGE"` // a string, or an array of bytes when it is not text
}

func (l journalLine) at() time.Time {
	us, err := strconv.ParseInt(l.Time, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMicro(us).UTC()
}

func (l journalLine) text() string {
	var s string
	if json.Unmarshal(l.Message, &s) == nil {
		return s
	}
	var raw []int
	if json.Unmarshal(l.Message, &raw) != nil {
		return ""
	}
	b := make([]byte, len(raw))
	for i, v := range raw {
		b[i] = byte(v)
	}
	return strings.ToValidUTF8(string(b), "�")
}

// source names who failed: the unit systemd talks about, the kernel, the program, or its unit.
func (l journalLine) source() string {
	switch {
	case l.Unit != "":
		return l.Unit
	case l.Transport == "kernel":
		return "kernel"
	case l.Identifier != "" && !strings.HasPrefix(l.Identifier, "("): // "(node)" is systemd about to run node
		return l.Identifier
	}
	return cmp.Or(l.From, l.Identifier)
}

func journalLines(out string) []journalLine {
	var lines []journalLine
	for line := range strings.Lines(out) {
		var l journalLine
		// journalctl also prints hints, which are no JSON.
		if json.Unmarshal([]byte(line), &l) == nil && !l.at().IsZero() {
			lines = append(lines, l)
		}
	}
	return lines
}

// FromJournal builds the report from the outputs of JournalQueries, in that order, and UncleanQuery.
func FromJournal(outputs []string, unclean string) Report {
	var entries []entry
	r := Report{}
	for i, out := range outputs {
		lines := journalLines(out)
		for _, l := range lines {
			level := "error"
			if p, err := strconv.Atoi(l.Priority); err == nil && p <= 2 {
				level = "critical"
			}
			entries = append(entries, entry{l.Cursor, level, l.source(), l.text(), l.at()})
		}
		if i == len(JournalQueries)-1 && len(lines) >= journalLimit {
			since := slices.MinFunc(lines, func(a, b journalLine) int { return a.at().Compare(b.at()) }).at()
			r.Since = &since
		}
	}
	boots := map[string]time.Time{}
	for _, l := range journalLines(unclean) { // one line per log file, so count each start once
		if first, ok := boots[l.Boot]; !ok || l.at().Before(first) {
			boots[l.Boot] = l.at()
		}
	}
	for _, at := range boots {
		r.Unclean = append(r.Unclean, at)
	}
	return r.finish(entries)
}

// WindowsScript prints the errors of the last days as JSON.
const WindowsScript = `[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)
$since=(Get-Date).AddDays(-7)
$e=@(Get-WinEvent -FilterHashtable @{LogName='System','Application';Level=1,2;StartTime=$since} -MaxEvents 2000 -ErrorAction SilentlyContinue)
$e+=@(Get-WinEvent -FilterHashtable @{LogName='System';ProviderName='EventLog';Id=6008;StartTime=(Get-Date).AddDays(-30)} -ErrorAction SilentlyContinue)
ConvertTo-Json -Compress -Depth 3 @($e | ForEach-Object { @{id=$_.Id;level=$_.Level;source=$_.ProviderName;record="$($_.LogName) $($_.RecordId)";time=$_.TimeCreated.ToUniversalTime().ToString('o');message=($_.Message -split "\r?\n" | Where-Object { $_ } | Select-Object -First 1)} })`

// FromWindows builds the report from WindowsScript's output.
func FromWindows(out string) (Report, error) {
	var rows []struct {
		ID      int       `json:"id"`
		Level   int       `json:"level"`
		Source  string    `json:"source"`
		Record  string    `json:"record"`
		Time    time.Time `json:"time"`
		Message string    `json:"message"`
	}
	if out = strings.TrimSpace(out); out != "" && out != "null" {
		if err := json.Unmarshal([]byte(out), &rows); err != nil {
			return Report{}, err
		}
	}
	var entries []entry
	r := Report{}
	seen := map[string]bool{}
	for _, e := range rows {
		if e.ID == 6008 && e.Source == "EventLog" { // "The previous system shutdown was unexpected"
			if !seen[e.Record] {
				seen[e.Record] = true
				r.Unclean = append(r.Unclean, e.Time.UTC())
			}
			continue
		}
		level := "error"
		if e.Level == 1 {
			level = "critical"
		}
		entries = append(entries, entry{e.Record, level, e.Source, e.Message, e.Time.UTC()})
	}
	return r.finish(entries), nil
}

var numbers = regexp.MustCompile(`0x[0-9a-fA-F]+|\b[0-9a-f]{8,}\b|[0-9]+`)

// finish groups the entries: critical ones first, then the most recent.
func (r Report) finish(entries []entry) Report {
	groups := map[string]*Event{}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.message == "" || (e.id != "" && seen[e.id]) {
			continue
		}
		seen[e.id] = true
		// Process numbers and addresses differ each time; the rest is the same problem.
		key := e.level + "\x00" + e.source + "\x00" + numbers.ReplaceAllString(e.message, "#")
		g := groups[key]
		if g == nil {
			g = &Event{Level: e.level, Source: e.source, First: e.at}
			groups[key] = g
		}
		g.Count++
		if e.at.Before(g.First) {
			g.First = e.at
		}
		if !e.at.Before(g.Last) {
			g.Last, g.Message = e.at, shorten(e.message)
		}
	}
	r.Days, r.Events = Days, make([]Event, 0, len(groups))
	for _, g := range groups {
		r.Events = append(r.Events, *g)
	}
	slices.SortFunc(r.Events, func(a, b Event) int {
		if a.Level != b.Level {
			return strings.Compare(a.Level, b.Level) // "critical" sorts before "error"
		}
		return b.Last.Compare(a.Last)
	})
	r.Events = r.Events[:min(len(r.Events), maxGroups)]
	if r.Unclean == nil {
		r.Unclean = []time.Time{}
	}
	slices.SortFunc(r.Unclean, func(a, b time.Time) int { return b.Compare(a) })
	return r
}

func shorten(s string) string {
	s = strings.TrimSpace(s)
	if runes := []rune(s); len(runes) > maxMessage {
		return string(runes[:maxMessage]) + "…"
	}
	return s
}
