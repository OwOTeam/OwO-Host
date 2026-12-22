package agent

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"owohost/internal/hostadmin"
	"owohost/internal/update"
)

// Backup is one backup or upload left by installing, updating or deploying the panel.
type Backup struct {
	ID       string    `json:"id"`   // kind/name; a delete names nothing else
	Kind     string    `json:"kind"` // deploy, update, migrate, upload
	Path     string    `json:"path"`
	Bytes    int64     `json:"bytes"`
	Modified time.Time `json:"modified"`
	// Kept is set on the newest deploy backup (the current rollback) and the running version's
	// upload: they are not deleted.
	Kept bool `json:"kept"`
}

var deployBackup = regexp.MustCompile(`^owohost-\d{8}-\d{4}$`)

// backupList finds the panel's backups. It reads only fixed places and lists only directories.
func (a *Agent) backupList(ctx context.Context) []Backup {
	list := a.uploads(ctx)
	// add lists the directory dir/name; the ID is the kind and, where two places share a kind,
	// the place's tag, so every ID is unique.
	add := func(kind, tag, dir, name string) {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() {
			return
		}
		list = append(list, Backup{ID: kind + "/" + tag + name, Kind: kind, Path: path, Bytes: dirSize(path), Modified: info.ModTime()})
	}
	entries, _ := os.ReadDir(a.Paths.Backups)
	for _, e := range entries {
		if deployBackup.MatchString(e.Name()) {
			add("deploy", "", a.Paths.Backups, e.Name())
		}
	}
	places := []struct{ kind, tag, dir string }{
		{"update", "", filepath.Join(a.Paths.Backups, "owohost")},
		{"migrate", "", filepath.Join(a.Paths.Backups, "owohost-migrate")},
		{"migrate", "owovm-", filepath.Join(a.Paths.Backups, "owovm")},
	}
	for _, p := range places {
		inner, _ := os.ReadDir(p.dir)
		for _, e := range inner {
			add(p.kind, p.tag, p.dir, e.Name())
		}
	}
	// Keep the newest deploy backup and the upload of the version that is running.
	newest := -1
	_, running, _ := strings.Cut(update.Version, "+")
	for i, b := range list {
		if b.Kind == "deploy" && (newest < 0 || b.Modified.After(list[newest].Modified)) {
			newest = i
		}
		if b.Kind == "upload" && (filepath.Base(b.Path) == running || filepath.Base(b.Path) == update.Version) {
			list[i].Kept = true
		}
	}
	if newest >= 0 {
		list[newest].Kept = true
	}
	slices.SortFunc(list, func(x, y Backup) int { return y.Modified.Compare(x.Modified) })
	return list
}

// uploads lists the folders in owohost-deploy in the panel user's home, where deploys upload new
// versions. The user may have put a link there, so it is read, and later deleted, as that user.
func (a *Agent) uploads(ctx context.Context) []Backup {
	f, err := a.readAccounts()
	if err != nil {
		return nil
	}
	u, ok := f.user(a.Self)
	if !ok || !filepath.IsAbs(u.Home) {
		return nil
	}
	dir := filepath.Join(u.Home, "owohost-deploy")
	// One record for each file and folder: type, size, modification time and path below dir. Only
	// what could be read counts, so a failure (no such folder, most often) needs no other answer.
	out, _ := a.asUser(ctx, u, "", "find", dir+"/", "-mindepth", "1", "-printf", `%y\t%s\t%T@\t%P\0`)
	var list []Backup
	size := map[string]int64{}
	for _, record := range strings.Split(out, "\x00") {
		field := strings.SplitN(record, "\t", 4)
		if len(field) != 4 {
			continue
		}
		name, _, nested := strings.Cut(field[3], "/")
		switch {
		case field[0] == "d" && !nested:
			seconds, _ := strconv.ParseFloat(field[2], 64)
			list = append(list, Backup{ID: "upload/" + name, Kind: "upload", Path: filepath.Join(dir, name), Modified: time.Unix(int64(seconds), 0)})
		case field[0] == "f" && nested:
			n, _ := strconv.ParseInt(field[1], 10, 64)
			size[name] += n
		}
	}
	for i := range list {
		list[i].Bytes = size[filepath.Base(list[i].Path)]
	}
	return list
}

func dirSize(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

func (a *Agent) backups(r *http.Request) (any, error) {
	list := a.backupList(r.Context())
	if list == nil {
		list = []Backup{}
	}
	return map[string]any{"backups": list}, nil
}

// deleteBackup removes one listed backup, found again by its ID: the request names no path.
func (a *Agent) deleteBackup(r *http.Request) (any, error) {
	id := r.PathValue("kind") + "/" + r.PathValue("name")
	list := a.backupList(r.Context())
	i := slices.IndexFunc(list, func(b Backup) bool { return b.ID == id })
	if i < 0 {
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	if list[i].Kept {
		return nil, hostadmin.Fail(http.StatusConflict, "kept")
	}
	if list[i].Kind == "upload" {
		if _, err := a.run(r.Context(), time.Minute, "", "deleteFailed", "runuser", "-u", a.Self, "--", "rm", "-rf", "--", list[i].Path); err != nil {
			return nil, err
		}
	} else if err := os.RemoveAll(list[i].Path); err != nil {
		return nil, &hostadmin.Error{Status: http.StatusBadGateway, Code: "deleteFailed", Detail: err.Error()}
	}
	return map[string]any{"deleted": list[i]}, nil
}
