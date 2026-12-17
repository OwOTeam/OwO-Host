package agent

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"owohost/internal/hostadmin"
)

// CleanupItem is one kind of disposable data on the host: what it is, how much, and examples.
type CleanupItem struct {
	ID    string   `json:"id"`
	Bytes int64    `json:"bytes"`
	Count int      `json:"count"`
	Names []string `json:"names,omitempty"` // at most 20, for the confirmation
}

// cleanups are the kinds offered, in the order shown. Each is safe to remove on a running host:
// apt downloads its packages again when needed, autoremove takes only what nothing depends on
// (never the running kernel), journald keeps the last two weeks, crash reports are only reports.
var cleanups = []string{"aptCache", "autoremove", "journal", "crash"}

func (a *Agent) cleanupList(r *http.Request) (any, error) {
	items := make([]CleanupItem, 0, len(cleanups))
	for _, id := range cleanups {
		items = append(items, a.measure(r, id))
	}
	return map[string]any{"items": items}, nil
}

func (a *Agent) measure(r *http.Request, id string) CleanupItem {
	item := CleanupItem{ID: id}
	switch id {
	case "aptCache":
		item.Bytes, item.Count, item.Names = dirUsage(a.Paths.AptArchives, func(name string) bool { return strings.HasSuffix(name, ".deb") })
	case "journal":
		item.Bytes, item.Count, _ = dirUsage(a.Paths.Journal, func(name string) bool { return strings.HasSuffix(name, ".journal~") || strings.Contains(name, "@") })
	case "crash":
		item.Bytes, item.Count, item.Names = dirUsage(a.Paths.Crash, func(string) bool { return true })
	case "autoremove":
		if !a.Run.Has("apt-get") {
			return item
		}
		out, err := a.Run.Run(r.Context(), "", "apt-get", "--simulate", "--purge", "autoremove")
		if err != nil {
			return item
		}
		var pkgs []string
		for _, line := range strings.Split(out, "\n") {
			if f := strings.Fields(line); len(f) > 1 && (f[0] == "Purg" || f[0] == "Remv") {
				pkgs = append(pkgs, f[1])
			}
		}
		item.Count = len(pkgs)
		item.Names = pkgs[:min(len(pkgs), 20)]
		if len(pkgs) > 0 {
			sizes, _ := a.Run.Run(r.Context(), "", "dpkg-query", append([]string{"--show", "--showformat=${Installed-Size}\n"}, pkgs...)...)
			for _, s := range strings.Fields(sizes) {
				kib, _ := strconv.ParseInt(s, 10, 64)
				item.Bytes += kib << 10
			}
		}
	}
	return item
}

// dirUsage adds up the regular files under dir that keep accepts by name. Only archived journal
// files count for the journal: the active ones are not removed.
func dirUsage(dir string, keep func(string) bool) (int64, int, []string) {
	var total int64
	var count int
	var names []string
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !keep(d.Name()) {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
			count++
			if len(names) < 20 {
				names = append(names, d.Name())
			}
		}
		return nil
	})
	return total, count, names
}

// cleanup removes one kind and answers with what is left of it.
func (a *Agent) cleanup(r *http.Request) (any, error) {
	id := r.PathValue("id")
	var out string
	var err error
	switch id {
	case "aptCache":
		out, err = a.Run.Run(r.Context(), "", "apt-get", "clean")
	case "autoremove":
		out, err = a.Run.Run(r.Context(), "", "apt-get", "--yes", "--purge", "autoremove")
	case "journal":
		out, err = a.Run.Run(r.Context(), "", "journalctl", "--vacuum-time=14d")
	case "crash":
		entries, _ := os.ReadDir(a.Paths.Crash)
		for _, e := range entries {
			if e.Type().IsRegular() {
				if e := os.Remove(filepath.Join(a.Paths.Crash, e.Name())); e != nil && err == nil {
					err, out = e, e.Error()
				}
			}
		}
	default:
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	if err != nil {
		return nil, &hostadmin.Error{Status: http.StatusBadGateway, Code: "cleanupFailed", Detail: lastLine(out)}
	}
	return a.measure(r, id), nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
