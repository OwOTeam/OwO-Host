package agent

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"time"

	"owohost/internal/hostadmin"
	"owohost/internal/syslog"
)

var unitName = regexp.MustCompile(`^[A-Za-z0-9@._:\\-]{1,128}$`)

// logs answers one kind of log for the logs page. Every journalctl call has fixed arguments; the
// filters are checked before they become arguments.
func (a *Agent) logs(r *http.Request) (any, error) {
	q := r.URL.Query()
	since, ok := syslog.Ranges[q.Get("range")]
	if !ok {
		since = syslog.Ranges["24h"]
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	journal := func(args ...string) ([]syslog.Entry, error) {
		if !a.Run.Has("journalctl") {
			return nil, hostadmin.Fail(http.StatusConflict, "noJournal")
		}
		out, err := a.run(ctx, 30*time.Second, "", "logsFailed", "journalctl", append([]string{"--no-pager", "--output=json", "--since=" + since}, args...)...)
		if err != nil {
			return nil, err
		}
		return syslog.ParseJournal(out), nil
	}
	// boots tells which "open" sessions a reboot ended; without the list none are closed.
	boots := func() []syslog.Boot {
		out, err := a.run(ctx, 30*time.Second, "", "logsFailed", "journalctl", "--list-boots", "--output=json", "--no-pager")
		if err != nil {
			return nil
		}
		return syslog.Boots(out)
	}
	switch r.PathValue("kind") {
	case "ssh":
		e, err := journal("--identifier=sshd", "--identifier=sshd-session", "--lines=20000")
		if err != nil {
			return nil, err
		}
		r := syslog.SSH(e)
		syslog.EndConnectionsAtShutdown(&r, boots())
		return r, nil
	case "sudo":
		e, err := journal("--identifier=sudo", "--lines=5000")
		if err != nil {
			return nil, err
		}
		return map[string]any{"events": syslog.Sudo(e)}, nil
	case "sessions":
		e, err := journal("--identifier=systemd-logind", "--lines=5000")
		if err != nil {
			return nil, err
		}
		spans := syslog.Sessions(e)
		syslog.EndSpansAtShutdown(spans, boots())
		return map[string]any{"spans": spans}, nil
	case "system", "kernel":
		args := []string{"--lines=" + strconv.Itoa(syslog.MaxEntries)}
		if r.PathValue("kind") == "kernel" {
			args = append(args, "--dmesg")
		}
		if p := q.Get("priority"); p != "" {
			n, err := strconv.Atoi(p)
			if err != nil || n < 0 || n > 7 {
				return nil, hostadmin.Fail(http.StatusBadRequest, "invalid")
			}
			args = append(args, "--priority=0.."+p)
		}
		if u := q.Get("unit"); u != "" {
			if !unitName.MatchString(u) {
				return nil, hostadmin.Fail(http.StatusBadRequest, "invalid")
			}
			args = append(args, "--unit="+u)
		}
		if text := q.Get("q"); text != "" {
			if len(text) > 100 || regexp.MustCompile(`[\x00-\x1f]`).MatchString(text) {
				return nil, hostadmin.Fail(http.StatusBadRequest, "invalid")
			}
			// Plain text, not a pattern: journalctl --grep takes a regular expression.
			args = append(args, "--case-sensitive=false", "--grep="+regexp.QuoteMeta(text))
		}
		e, err := journal(args...)
		if err != nil {
			// --grep fails when nothing matches.
			if e := hostadmin.AsError(err); e != nil && q.Get("q") != "" {
				return map[string]any{"entries": []syslog.Entry{}}, nil
			}
			return nil, err
		}
		slices.Reverse(e)
		return map[string]any{"entries": e}, nil
	case "packages":
		data, err := os.ReadFile(a.Paths.AptHistory)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		return map[string]any{"changes": syslog.Packages(string(data), time.Local)}, nil
	case "boots":
		out, err := a.run(ctx, 30*time.Second, "", "logsFailed", "journalctl", "--list-boots", "--output=json", "--no-pager")
		if err != nil {
			return nil, err
		}
		return map[string]any{"boots": syslog.Boots(out)}, nil
	}
	return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
}
