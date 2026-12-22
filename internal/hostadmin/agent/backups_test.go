package agent

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"owohost/internal/hostadmin"
	"owohost/internal/update"
)

// asSelf really runs what the helper asks to run as the panel's user, which is this test's user.
type asSelf struct{ *fake }

func (r *asSelf) Run(ctx context.Context, input, name string, args ...string) (string, error) {
	r.fake.Run(ctx, input, name, args...)
	if name != "runuser" || len(args) < 4 || args[0] != "-u" || args[1] != "vmowner" || args[2] != "--" {
		return "", errors.New("not run as the panel's user")
	}
	return Exec{}.Run(ctx, input, args[3], args[4:]...)
}

func TestBackupsListKeepAndDeleteByID(t *testing.T) {
	a, f, p := newAgent(t)
	root, home := t.TempDir(), t.TempDir()
	a.Paths.Backups = root
	a.Run = &asSelf{fake: f}
	os.WriteFile(p.Passwd, []byte("vmowner:x:1000:1000::"+home+":/bin/bash\n"), 0o644)
	old := update.Version
	update.Version = "v0.9.0+c547269"
	defer func() { update.Version = old }()
	mk := func(path string, size int, age time.Duration) {
		os.MkdirAll(path, 0o755)
		os.WriteFile(filepath.Join(path, "owohost"), make([]byte, size), 0o644)
		at := time.Now().Add(-age)
		os.Chtimes(path, at, at)
	}
	mk(filepath.Join(root, "owohost-20261218-0058"), 10, 20*time.Hour)
	mk(filepath.Join(root, "owohost-20261218-2000"), 20, time.Hour)
	mk(filepath.Join(root, "owohost", "20261216-022822"), 5, 48*time.Hour)
	mk(filepath.Join(root, "owovm", "20261215-212532"), 7, 72*time.Hour)
	mk(filepath.Join(home, "owohost-deploy", "c547269"), 30, 2*time.Hour)
	mk(filepath.Join(home, "owohost-deploy", "eb898d2"), 30, 19*time.Hour)
	os.WriteFile(filepath.Join(root, "dpkg.status.0"), []byte("not ours"), 0o644)
	os.MkdirAll(filepath.Join(root, "apt"), 0o755) // not ours either

	got := map[string]Backup{}
	for _, b := range a.backupList(t.Context()) {
		got[b.ID] = b
	}
	if len(got) != 6 {
		t.Fatalf("%+v", got)
	}
	if !got["deploy/owohost-20261218-2000"].Kept || got["deploy/owohost-20261218-0058"].Kept {
		t.Fatal("the newest deploy backup is kept, older ones are not")
	}
	if !got["upload/c547269"].Kept || got["upload/eb898d2"].Kept || got["upload/eb898d2"].Bytes != 30 {
		t.Fatalf("the running version's upload is kept: %+v", got)
	}
	if got["migrate/owovm-20261215-212532"].Kind != "migrate" || got["update/20261216-022822"].Kind != "update" {
		t.Fatalf("%+v", got)
	}

	del := func(kind, name string) error {
		r := httptest.NewRequest("DELETE", "/v1/backups/"+kind+"/"+name, nil)
		r.SetPathValue("kind", kind)
		r.SetPathValue("name", name)
		_, err := a.deleteBackup(r)
		return err
	}
	if err := del("upload", "eb898d2"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "owohost-deploy", "eb898d2")); !os.IsNotExist(err) {
		t.Fatal("not deleted")
	}
	// Root never touches what lies in the home: the user may have put a link there.
	if !f.ran("runuser -u vmowner -- rm -rf -- " + filepath.Join(home, "owohost-deploy", "eb898d2")) {
		t.Fatalf("%v", f.calls)
	}
	if hostadmin.AsError(del("deploy", "owohost-20261218-2000")).Code != "kept" || hostadmin.AsError(del("upload", "c547269")).Code != "kept" {
		t.Fatal("kept ones are refused")
	}
	for _, try := range [][2]string{{"deploy", "../apt"}, {"upload", ".."}, {"deploy", "apt"}, {"other", "x"}} {
		if hostadmin.AsError(del(try[0], try[1])).Code != "notFound" {
			t.Errorf("%v accepted", try)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "apt")); err != nil {
		t.Fatal("something not listed was touched")
	}
}
