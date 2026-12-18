package agent

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"owohost/internal/hostadmin"
)

func cleanupAgent(t *testing.T) (*Agent, *fake) {
	a, f, _ := newAgent(t)
	dir := t.TempDir()
	a.Paths.AptArchives, a.Paths.Journal, a.Paths.Crash = filepath.Join(dir, "apt"), filepath.Join(dir, "journal"), filepath.Join(dir, "crash")
	for path, size := range map[string]int{
		"apt/a.deb": 100, "apt/lock": 5, "apt/partial/b.deb": 50,
		"journal/m/system.journal": 1000, "journal/m/system@0001.journal": 300, "journal/m/user-1000.journal~": 20,
		"crash/x.crash": 7,
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o755)
		os.WriteFile(filepath.Join(dir, path), make([]byte, size), 0o644)
	}
	// The archived journal files are 30 days old, except one from yesterday, which stays.
	old := a.Now().Add(-30 * 24 * time.Hour)
	for _, name := range []string{"journal/m/system@0001.journal", "journal/m/user-1000.journal~", "journal/m/system.journal"} {
		os.Chtimes(filepath.Join(dir, name), old, old)
	}
	os.WriteFile(filepath.Join(dir, "journal/m/system@0002.journal"), make([]byte, 77), 0o644)
	recent := a.Now().Add(-24 * time.Hour)
	os.Chtimes(filepath.Join(dir, "journal/m/system@0002.journal"), recent, recent)
	f.answers["apt-get --simulate --purge autoremove"] = "Reading package lists...\nPurg linux-image-6.12.100-amd64 [6.12.100-1]\nPurg libold1 [1.0]\n"
	f.answers["dpkg-query --show --showformat=${Installed-Size}\n linux-image-6.12.100-amd64 libold1"] = "400000\n12\n"
	return a, f
}

func TestCleanupMeasuresOnlyWhatMayGo(t *testing.T) {
	a, _ := cleanupAgent(t)
	list, err := a.cleanupList(httptest.NewRequest("GET", "/v1/cleanup", nil))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]CleanupItem{}
	for _, item := range list.(map[string]any)["items"].([]CleanupItem) {
		got[item.ID] = item
	}
	// The active journal files and apt's lock are not counted.
	if got["aptCache"].Bytes != 150 || got["journal"].Bytes != 320 || got["crash"].Count != 1 {
		t.Fatalf("%+v", got)
	}
	if r := got["autoremove"]; r.Count != 2 || r.Bytes != 400012<<10 || r.Names[0] != "linux-image-6.12.100-amd64" {
		t.Fatalf("autoremove: %+v", r)
	}
}

func TestCleanupRunsFixedCommands(t *testing.T) {
	a, f := cleanupAgent(t)
	for id, line := range map[string]string{"aptCache": "apt-get clean", "autoremove": "apt-get --yes --purge autoremove", "journal": "journalctl --vacuum-time=14d"} {
		req := httptest.NewRequest("POST", "/v1/cleanup/"+id, nil)
		req.SetPathValue("id", id)
		if _, err := a.cleanup(req); err != nil || !f.ran(line) {
			t.Fatalf("%s: %v %v", id, err, f.calls)
		}
	}
	req := httptest.NewRequest("POST", "/v1/cleanup/crash", nil)
	req.SetPathValue("id", "crash")
	if item, err := a.cleanup(req); err != nil || item.(CleanupItem).Count != 0 {
		t.Fatalf("crash: %v %v", item, err)
	}
	f.fail["apt-get clean"] = "E: Could not get lock /var/cache/apt/archives/lock"
	req = httptest.NewRequest("POST", "/v1/cleanup/aptCache", nil)
	req.SetPathValue("id", "aptCache")
	if _, err := a.cleanup(req); hostadmin.AsError(err) == nil || hostadmin.AsError(err).Detail != "E: Could not get lock /var/cache/apt/archives/lock" {
		t.Fatalf("failure: %v", err)
	}
	req = httptest.NewRequest("POST", "/v1/cleanup/home", nil)
	req.SetPathValue("id", "home")
	if _, err := a.cleanup(req); hostadmin.AsError(err).Code != "notFound" {
		t.Fatalf("unknown kind: %v", err)
	}
}
