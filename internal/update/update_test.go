package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"v1.0.0", "v1.0.1", -1},
		{"v1.2.0", "v1.10.0", -1},
		{"v0.1.0-rc.1", "v0.1.0", -1},
		{"v0.1.0-rc.1", "v0.1.0-rc.2", -1},
		{"v0.1.0-rc.2", "v0.1.0-rc.10", -1},
		{"v0.1.0-alpha", "v0.1.0-1", 1},
		{"v0.1.0-rc.1", "v0.2.0", -1},
		{"1.2.3", "v1.2.3+build5", 0},
		{"v2.0.0", "v1.9.9", 1},
	} {
		if got, err := Compare(c.a, c.b); err != nil || got != c.want {
			t.Errorf("Compare(%s, %s) = %d, %v; want %d", c.a, c.b, got, err, c.want)
		}
	}
	if _, err := Compare("dev", "v1.0.0"); err == nil {
		t.Error("dev is not a version")
	}
	if Newer("dev", "v1.0.0") || Newer("v1.0.0", "garbage") {
		t.Error("unreadable versions are never newer")
	}
}

// release is a fake GitHub with one signed release.
type fixture struct {
	t       *testing.T
	server  *httptest.Server
	pub     ed25519.PublicKey
	priv    ed25519.PrivateKey
	goos    string
	tag     string
	content []byte
	ctl     []byte // owohostctl in the archive, if any
	archive []byte
	assets  map[string][]byte
	latest  func(w http.ResponseWriter, r *http.Request)
	exe     string
	data    string
}

const currentVersion = "v1.0.0"

func newFixture(t *testing.T, goos string) *fixture {
	t.Helper()
	old := Version
	Version = currentVersion
	t.Cleanup(func() { Version = old })
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	f := &fixture{t: t, pub: pub, priv: priv, goos: goos, tag: "v1.1.0", content: []byte("new program v1.1.0")}
	f.exe = filepath.Join(t.TempDir(), "owohost")
	f.data = t.TempDir()
	if err := os.WriteFile(f.exe, []byte("old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.build(f.content)
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fixture) archiveName() string {
	if f.goos == "windows" {
		return "owo-host-" + f.tag + "-windows-x64.zip"
	}
	return "owo-host-" + f.tag + "-linux-x64.tar.gz"
}

// build packs program as the release archive and signs the checksum list.
func (f *fixture) build(program []byte) {
	inner := "owo-host-" + f.tag + "-" + f.goos + "-x64/owohost"
	if f.goos == "windows" {
		inner += ".exe"
	}
	files := []file{{inner, program}}
	if f.ctl != nil {
		files = append(files, file{strings.Replace(inner, "/owohost", "/owohostctl", 1), f.ctl})
	}
	f.archive = pack(f.t, f.goos, files...)
	sum := sha256.Sum256(f.archive)
	sums := []byte(hex.EncodeToString(sum[:]) + "  " + f.archiveName() + "\n")
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(f.priv, sums))
	f.assets = map[string][]byte{f.archiveName(): f.archive, sumsName: sums, sigName: []byte(sig)}
}

type file struct {
	name string
	data []byte
}

func pack(t *testing.T, goos string, files ...file) []byte {
	var buf bytes.Buffer
	if goos == "windows" {
		zw := zip.NewWriter(&buf)
		for _, f := range files {
			w, _ := zw.Create(f.name)
			w.Write(f.data)
		}
		zw.Close()
		return buf.Bytes()
	}
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.data)), Typeflag: tar.TypeReg})
		tw.Write(f.data)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func (f *fixture) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/repos/OwOTeam/OwO-Host/releases/latest" {
		if f.latest != nil {
			f.latest(w, r)
			return
		}
		var assets []Asset
		for name, data := range f.assets {
			assets = append(assets, Asset{Name: name, URL: f.server.URL + "/dl/" + name, Size: int64(len(data))})
		}
		w.Header().Set("ETag", `"v1"`)
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		json.NewEncoder(w).Encode(release{Tag: f.tag, Name: "OwO! Host " + f.tag, Notes: "- faster\n- <script>alert(1)</script>", URL: "https://github.com/x", Assets: assets})
		return
	}
	if name, ok := strings.CutPrefix(r.URL.Path, "/dl/"); ok {
		if data, found := f.assets[name]; found {
			w.Write(data)
			return
		}
	}
	http.NotFound(w, r)
}

func (f *fixture) updater(mutate ...func(*Options)) *Updater {
	o := Options{
		API:      f.server.URL,
		AllowURL: func(u *url.URL) bool { return u.Host == strings.TrimPrefix(f.server.URL, "http://") },
		DataDir:  f.data,
		Exe:      f.exe,
		Enabled:  true,
		Keys:     []ed25519.PublicKey{f.pub},
		GOOS:     f.goos,
		GOARCH:   "amd64",
		Verify: func(path, program, tag string) error {
			want := f.content
			if program == "owohostctl" {
				want = []byte("new ctl " + tag)
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, want) {
				return ErrVerifyFailed
			}
			return nil
		},
	}
	for _, m := range mutate {
		m(&o)
	}
	return New(o)
}

func (f *fixture) unchanged() {
	f.t.Helper()
	if got, _ := os.ReadFile(f.exe); string(got) != "old program" {
		f.t.Fatalf("the program changed: %q", got)
	}
	if _, err := os.Stat(f.exe + ".previous"); err == nil {
		f.t.Fatal("no previous copy should exist")
	}
	if _, err := os.Stat(f.exe + ".new"); err == nil {
		f.t.Fatal("a half-installed file was left behind")
	}
}

func TestCheckReportsANewerRelease(t *testing.T) {
	f := newFixture(t, "linux")
	u := f.updater()
	if err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := u.Status()
	if !s.Available || s.Latest.Tag != "v1.1.0" || s.Blocked != "" || s.Error != "" || s.CheckedAt == nil {
		t.Fatalf("%+v", s)
	}
	if !strings.Contains(s.Latest.Notes, "<script>") {
		t.Fatal("notes are plain text and must reach the page unchanged for it to escape them")
	}
	// The same ETag answers 304 and must keep the known release.
	if err := u.Check(context.Background()); err != nil || !u.Status().Available {
		t.Fatalf("second check: %v %+v", err, u.Status())
	}
}

func TestCheckStates(t *testing.T) {
	f := newFixture(t, "linux")
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   Error
	}{
		{"rate limit", 403, "", ErrRateLimited},
		{"no release", 404, "", ErrNoRelease},
		{"server error", 500, "", ErrBadResponse},
		{"prerelease", 200, `{"tag_name":"v9.0.0","prerelease":true}`, ErrBadResponse},
		{"not json", 200, "nope", ErrBadResponse},
	} {
		f.latest = func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.status)
			fmt.Fprint(w, c.body)
		}
		u := f.updater()
		if err := u.Check(context.Background()); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		if s := u.Status(); s.Error != string(c.want) || s.Available {
			t.Errorf("%s: %+v", c.name, s)
		}
	}
	f.server.Close()
	u := f.updater()
	if err := u.Check(context.Background()); !errors.Is(err, ErrOffline) {
		t.Errorf("offline: %v", err)
	}
	if err := f.updater(func(o *Options) { o.Enabled = false }).Check(context.Background()); err != nil {
		t.Error("a disabled updater must not contact anyone")
	}
}

func TestInstallReplacesTheProgramAndKeepsThePreviousOne(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			f := newFixture(t, goos)
			u := f.updater()
			u.Check(context.Background())
			replaced, err := u.Install(context.Background(), "v1.1.0")
			if err != nil || !replaced {
				t.Fatalf("replaced %v err %v", replaced, err)
			}
			if got, _ := os.ReadFile(f.exe); !bytes.Equal(got, f.content) {
				t.Fatalf("program is %q", got)
			}
			if prev, _ := os.ReadFile(f.exe + ".previous"); string(prev) != "old program" {
				t.Fatalf("previous is %q", prev)
			}
			if _, err := os.Stat(StagedDir(f.data)); err == nil {
				t.Fatal("the staged download must be removed after installing")
			}
			if err := Rollback(f.exe); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(f.exe); string(got) != "old program" {
				t.Fatalf("after rollback the program is %q", got)
			}
		})
	}
}

func TestInstallRefusesAnythingUnverified(t *testing.T) {
	type tamper func(f *fixture)
	for _, c := range []struct {
		name string
		do   tamper
		want error
	}{
		{"archive changed after signing", func(f *fixture) {
			f.assets[f.archiveName()] = pack(f.t, f.goos, file{"owo-host-v1.1.0-linux-x64/owohost", []byte("evil")})
		}, ErrHashMismatch},
		{"signed by another key", func(f *fixture) {
			_, other, _ := ed25519.GenerateKey(rand.Reader)
			f.priv = other
			f.build(f.content)
		}, ErrBadSignature},
		{"signature is garbage", func(f *fixture) { f.assets[sigName] = []byte("not a signature") }, ErrBadSignature},
		{"checksum list edited", func(f *fixture) {
			f.assets[sumsName] = bytes.Replace(f.assets[sumsName], []byte(" "), []byte("0 "), 1)
		}, ErrBadSignature},
		{"archive missing from the list", func(f *fixture) {
			sums := []byte(strings.Repeat("a", 64) + "  other.zip\n")
			f.assets[sumsName] = sums
			f.assets[sigName] = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(f.priv, sums)))
		}, ErrBadChecksums},
		{"program is not the expected build", func(f *fixture) { f.content = []byte("something else") }, ErrVerifyFailed},
		{"wrong file inside the archive", func(f *fixture) {
			f.archive = pack(f.t, f.goos, file{"../../etc/owohost", []byte("x")})
			sum := sha256.Sum256(f.archive)
			sums := []byte(hex.EncodeToString(sum[:]) + "  " + f.archiveName() + "\n")
			f.assets[f.archiveName()] = f.archive
			f.assets[sumsName] = sums
			f.assets[sigName] = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(f.priv, sums)))
		}, ErrBadArchive},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, "linux")
			c.do(f)
			u := f.updater()
			u.Check(context.Background())
			if _, err := u.Install(context.Background(), "v1.1.0"); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			f.unchanged()
			if u.Status().Installing {
				t.Fatal("a failed install must not stay busy")
			}
		})
	}
}

func TestInstallIsBlockedWhenItCannotBeTrusted(t *testing.T) {
	for _, c := range []struct {
		name    string
		mutate  func(*Options)
		version string
		drop    string
		want    string
	}{
		{"development build", nil, "dev", "", BlockedDev},
		{"no signing key compiled in", func(o *Options) { o.Keys = []ed25519.PublicKey{} }, currentVersion, "", BlockedNoKey},
		{"unsupported system", func(o *Options) { o.GOARCH = "arm64" }, currentVersion, "", BlockedPlatform},
		{"release has no signature", nil, currentVersion, sigName, BlockedNoSig},
		{"release has no archive for this system", nil, currentVersion, "archive", BlockedNoAsset},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, "linux")
			if c.drop == "archive" {
				delete(f.assets, f.archiveName())
			} else if c.drop != "" {
				delete(f.assets, c.drop)
			}
			var mutate []func(*Options)
			if c.mutate != nil {
				mutate = append(mutate, c.mutate)
			}
			u := f.updater(mutate...)
			Version = c.version
			u.Check(context.Background())
			Version = c.version
			if c.version == "dev" {
				// A dev build cannot compare versions, so it never reports an update at all.
				if s := u.Status(); s.Available {
					t.Fatalf("%+v", s)
				}
				return
			}
			if s := u.Status(); !s.Available || s.Blocked != c.want {
				t.Fatalf("status %+v, want blocked %q", s, c.want)
			}
			if _, err := u.Install(context.Background(), "v1.1.0"); !errors.Is(err, ErrBlocked) {
				t.Fatalf("got %v", err)
			}
			f.unchanged()
		})
	}
}

func TestInstallOnlyTakesTheVersionThatWasChecked(t *testing.T) {
	f := newFixture(t, "linux")
	u := f.updater()
	if _, err := u.Install(context.Background(), "v1.1.0"); !errors.Is(err, ErrStale) {
		t.Fatalf("before any check: %v", err)
	}
	u.Check(context.Background())
	if _, err := u.Install(context.Background(), "v9.9.9"); !errors.Is(err, ErrStale) {
		t.Fatalf("a version the page never saw: %v", err)
	}
	f.unchanged()
}

func TestRedirectsOutsideTheAllowListAreRefused(t *testing.T) {
	f := newFixture(t, "linux")
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("evil")) }))
	defer evil.Close()
	f.latest = func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(release{Tag: f.tag, Assets: []Asset{
			{Name: f.archiveName(), URL: f.server.URL + "/redirect"},
			{Name: sumsName, URL: f.server.URL + "/dl/" + sumsName},
			{Name: sigName, URL: f.server.URL + "/dl/" + sigName},
		}})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, evil.URL, http.StatusFound) })
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, evil.URL, http.StatusFound)
			return
		}
		f.serve(w, r)
	}))
	defer front.Close()
	f.server = front
	u := f.updater(func(o *Options) {
		o.API = front.URL
		o.AllowURL = func(x *url.URL) bool { return x.Host == strings.TrimPrefix(front.URL, "http://") }
	})
	u.Check(context.Background())
	if _, err := u.Install(context.Background(), "v1.1.0"); !errors.Is(err, ErrUntrustedURL) {
		t.Fatalf("got %v", err)
	}
	f.unchanged()
	// Only GitHub's own hosts pass the default rule.
	for address, want := range map[string]bool{
		"https://github.com/OwOTeam/OwO-Host/releases/download/v1/x": true,
		"https://objects.githubusercontent.com/x":                    true,
		"http://github.com/x":                                        false,
		"https://github.com.evil.example/x":                          false,
		"https://evil.example/github.com":                            false,
	} {
		parsed, _ := url.Parse(address)
		if githubHosts(parsed) != want {
			t.Errorf("%s: want %v", address, want)
		}
	}
}

func TestReadOnlyProgramLeavesAVerifiedDownloadToApply(t *testing.T) {
	f := newFixture(t, "linux")
	u := f.updater(func(o *Options) { o.CanReplace = func(string) bool { return false } })
	u.Check(context.Background())
	replaced, err := u.Install(context.Background(), "v1.1.0")
	if err != nil || replaced {
		t.Fatalf("replaced %v err %v", replaced, err)
	}
	f.unchanged()
	s := u.Status()
	if s.Staged != "v1.1.0" || !strings.Contains(s.ApplyCommand, "apply-update -data "+f.data) {
		t.Fatalf("%+v", s)
	}
	// Apply checks everything again, so a tampered staging directory is refused.
	stage := StagedDir(f.data)
	archive := filepath.Join(stage, f.archiveName())
	original, _ := os.ReadFile(archive)
	os.WriteFile(archive, append(original, 'x'), 0o600)
	if _, err := Apply(stage, f.exe, []ed25519.PublicKey{f.pub}, "linux", u.o.Verify); !errors.Is(err, ErrHashMismatch) {
		t.Fatalf("tampered archive: %v", err)
	}
	os.WriteFile(archive, original, 0o600)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := Apply(stage, f.exe, []ed25519.PublicKey{other}, "linux", u.o.Verify); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("unknown key: %v", err)
	}
	f.unchanged()
	tag, err := Apply(stage, f.exe, []ed25519.PublicKey{f.pub}, "linux", u.o.Verify)
	if err != nil || tag != "v1.1.0" {
		t.Fatalf("%s %v", tag, err)
	}
	if got, _ := os.ReadFile(f.exe); !bytes.Equal(got, f.content) {
		t.Fatalf("program is %q", got)
	}
	if _, err := Apply(stage, f.exe, []ed25519.PublicKey{f.pub}, "linux", u.o.Verify); !errors.Is(err, ErrNothingStaged) {
		t.Fatalf("applying twice: %v", err)
	}
}

// withCtl installs an old owohostctl beside the panel and packs ctl into the release.
func (f *fixture) withCtl(ctl []byte) string {
	f.t.Helper()
	path := filepath.Join(filepath.Dir(f.exe), "owohostctl")
	if err := os.WriteFile(path, []byte("old ctl"), 0o755); err != nil {
		f.t.Fatal(err)
	}
	f.ctl = ctl
	f.build(f.content)
	return path
}

func content(t *testing.T, path string) string {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

func TestInstallReplacesOwohostctlToo(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		f := newFixture(t, goos)
		ctl := f.withCtl([]byte("new ctl v1.1.0"))
		u := f.updater()
		u.Check(context.Background())
		if replaced, err := u.Install(context.Background(), "v1.1.0"); err != nil || !replaced {
			t.Fatalf("%s: replaced %v err %v", goos, replaced, err)
		}
		if got := content(t, f.exe) + ", " + content(t, ctl); got != "new program v1.1.0, new ctl v1.1.0" {
			t.Fatalf("%s: %s", goos, got)
		}
		if got := content(t, f.exe+".previous") + ", " + content(t, ctl+".previous"); got != "old program, old ctl" {
			t.Fatalf("%s: previous %s", goos, got)
		}
	}
}

func TestUpdateNeverInstallsOwohostctlWhereItIsNotUsed(t *testing.T) {
	f := newFixture(t, "linux")
	os.Remove(f.withCtl([]byte("new ctl v1.1.0")))
	u := f.updater()
	u.Check(context.Background())
	if replaced, err := u.Install(context.Background(), "v1.1.0"); err != nil || !replaced {
		t.Fatalf("replaced %v err %v", replaced, err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(f.exe), "owohostctl*")); len(left) > 0 {
		t.Fatalf("%v", left)
	}
}

func TestAProblemWithOwohostctlLeavesBothProgramsAsTheyWere(t *testing.T) {
	for _, c := range []struct {
		name   string
		ctl    []byte
		mutate func(*Options)
		want   error
	}{
		{"not in the archive", nil, func(*Options) {}, ErrBadArchive},
		{"another version", []byte("new ctl v1.0.9"), func(*Options) {}, ErrVerifyFailed},
		{"cannot be moved into place", []byte("new ctl v1.1.0"), func(o *Options) {
			o.Verify = func(path, program, _ string) error {
				if program == "owohostctl" {
					os.Remove(path) // the panel is swapped by the time this shows
				}
				return nil
			}
		}, os.ErrNotExist},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, "linux")
			ctl := f.withCtl(c.ctl)
			u := f.updater(c.mutate)
			u.Check(context.Background())
			if _, err := u.Install(context.Background(), "v1.1.0"); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			f.unchanged()
			if got := content(t, ctl); got != "old ctl" {
				t.Fatalf("owohostctl is %q", got)
			}
			if left, _ := filepath.Glob(filepath.Join(filepath.Dir(f.exe), "*.*")); len(left) > 0 {
				t.Fatalf("left behind: %v", left)
			}
		})
	}
}

// Windows cannot overwrite a running program; a directory that is not empty refuses it here too.
func TestSwapSetsAPreviousProgramStillInUseAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owohostctl.exe")
	os.WriteFile(path, []byte("old"), 0o755)
	os.WriteFile(path+".new", []byte("new"), 0o755)
	os.WriteFile(path+".previous.old-1", []byte("no longer running"), 0o755)
	os.MkdirAll(filepath.Join(path+".previous", "in-use"), 0o755)
	if err := swapIn(path); err != nil {
		t.Fatal(err)
	}
	if got := content(t, path) + ", " + content(t, path+".previous"); got != "new, old" {
		t.Fatal(got)
	}
	if aside, _ := filepath.Glob(path + ".previous.old-*"); len(aside) != 1 || strings.HasSuffix(aside[0], ".old-1") {
		t.Fatalf("%v", aside)
	}
}

func TestRollbackTakesOwohostctlAlongOnlyFromTheSameRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts as programs")
	}
	exe := filepath.Join(t.TempDir(), "owohost")
	ctl := exe + "ctl"
	script := func(path, version string) {
		os.WriteFile(path, []byte("#!/bin/sh\necho "+version+"\n"), 0o755)
	}
	now := func() string { return versionOf(exe, "owohost") + " " + versionOf(ctl, "owohostctl") }
	script(exe, "owohost v1.1.0")
	script(exe+".previous", "owohost v1.0.0")
	script(ctl, "owohostctl v1.1.0")
	script(ctl+".previous", "owohostctl v1.0.0")
	for _, want := range []string{"v1.0.0 v1.0.0", "v1.1.0 v1.1.0"} {
		if err := Rollback(exe); err != nil || now() != want {
			t.Fatalf("%s, want %s: %v", now(), want, err)
		}
	}
	script(ctl+".previous", "owohostctl v0.9.0") // installed separately
	if err := Rollback(exe); err != nil || now() != "v1.0.0 v1.1.0" {
		t.Fatalf("%s: %v", now(), err)
	}
}

func TestRollbackNeedsAPreviousProgram(t *testing.T) {
	if err := Rollback(filepath.Join(t.TempDir(), "owohost")); !errors.Is(err, ErrNoPrevious) {
		t.Fatalf("got %v", err)
	}
}

func TestManualChecksAreRateLimited(t *testing.T) {
	f := newFixture(t, "linux")
	hits := 0
	f.latest = func(w http.ResponseWriter, r *http.Request) {
		hits++
		json.NewEncoder(w).Encode(release{Tag: f.tag})
	}
	u := f.updater()
	if wait, err := u.CheckNow(context.Background()); wait != 0 || err != nil {
		t.Fatalf("first click: wait %v, error %v", wait, err)
	}
	for range 4 {
		wait, _ := u.CheckNow(context.Background())
		if wait <= 0 || wait > manualEvery {
			t.Fatalf("a repeated click must say how long to wait, got %v", wait)
		}
	}
	if hits != 1 {
		t.Fatalf("%d requests for 5 clicks", hits)
	}
}

func TestCompiledInKeysAreUsable(t *testing.T) {
	keys := decodeKeys(trustedKeys)
	if len(keys) != len(trustedKeys) {
		t.Fatalf("%d of %d compiled-in keys do not decode to an ed25519 public key", len(keys), len(trustedKeys))
	}
	if len(keys) == 0 {
		t.Fatal("a release build needs at least one trusted key, or panels can never update")
	}
}

func TestApplyNeverGoesBackwardsOrTrustsTheTagInTheJSON(t *testing.T) {
	f := newFixture(t, "linux")
	u := f.updater(func(o *Options) { o.CanReplace = func(string) bool { return false } })
	u.Check(context.Background())
	if _, err := u.Install(context.Background(), "v1.1.0"); err != nil {
		t.Fatal(err)
	}
	stage := StagedDir(f.data)
	keys := []ed25519.PublicKey{f.pub}

	// An older, validly signed release must not install over a newer program.
	Version = "v1.2.0"
	if _, err := Apply(stage, f.exe, keys, "linux", u.o.Verify); !errors.Is(err, ErrNotNewer) {
		t.Fatalf("a downgrade must be refused: %v", err)
	}
	Version = "v1.1.0"
	if _, err := Apply(stage, f.exe, keys, "linux", u.o.Verify); !errors.Is(err, ErrNotNewer) {
		t.Fatalf("the same version is not an update: %v", err)
	}
	Version = currentVersion

	// release.json is not signed. Claiming a higher tag for the same archive must not work.
	meta := filepath.Join(stage, "release.json")
	os.WriteFile(meta, []byte(`{"tag":"v9.9.9","archive":"`+f.archiveName()+`"}`), 0o600)
	if _, err := Apply(stage, f.exe, keys, "linux", u.o.Verify); !errors.Is(err, ErrBadArchive) {
		t.Fatalf("a forged tag must be refused: %v", err)
	}
	os.WriteFile(meta, []byte(`{"tag":"v1.1.0","archive":"../`+f.archiveName()+`"}`), 0o600)
	if _, err := Apply(stage, f.exe, keys, "linux", u.o.Verify); err == nil {
		t.Fatal("a path in the archive name must be refused")
	}
	f.unchanged()
}

func TestStagedFilesThatAreLinksAreRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating links needs extra rights on Windows")
	}
	f := newFixture(t, "linux")
	u := f.updater(func(o *Options) { o.CanReplace = func(string) bool { return false } })
	u.Check(context.Background())
	u.Install(context.Background(), "v1.1.0")
	stage := StagedDir(f.data)
	secret := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(secret, []byte("not for the helper to read"), 0o600)
	for _, name := range []string{sumsName, sigName, "release.json", f.archiveName()} {
		path := filepath.Join(stage, name)
		original, _ := os.ReadFile(path)
		os.Remove(path)
		if err := os.Symlink(secret, path); err != nil {
			t.Fatal(err)
		}
		if _, err := Apply(stage, f.exe, []ed25519.PublicKey{f.pub}, "linux", u.o.Verify); err == nil {
			t.Fatalf("%s as a link must be refused", name)
		}
		os.Remove(path)
		os.WriteFile(path, original, 0o600)
	}
	f.unchanged()
	// Clearing deletes the link, not what it points at.
	os.Remove(filepath.Join(stage, sumsName))
	os.Symlink(secret, filepath.Join(stage, sumsName))
	ClearStaged(stage)
	if _, err := os.Stat(secret); err != nil {
		t.Fatal("ClearStaged followed a link")
	}
	if _, err := os.Stat(stage); err == nil {
		t.Fatal("the staging directory should be gone")
	}
}

func TestClearStagedLeavesDirectoriesAlone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "pending")
	os.MkdirAll(filepath.Join(dir, "inner"), 0o700)
	os.WriteFile(filepath.Join(dir, "release.json"), []byte("{}"), 0o600)
	os.WriteFile(filepath.Join(dir, "inner", "keep"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(dir, "unrelated.txt"), []byte("x"), 0o600)
	ClearStaged(dir)
	if _, err := os.Stat(filepath.Join(dir, "release.json")); err == nil {
		t.Fatal("known files go")
	}
	if _, err := os.Stat(filepath.Join(dir, "unrelated.txt")); err != nil {
		t.Fatal("files that are not ours stay")
	}
	if _, err := os.Stat(filepath.Join(dir, "inner", "keep")); err != nil {
		t.Fatal("a directory tree must never be deleted from a directory someone else can write")
	}
}

func TestResultFileAndAutoApplyShowInTheStatus(t *testing.T) {
	f := newFixture(t, "linux")
	result := filepath.Join(t.TempDir(), "run", "result.json")
	auto := false
	u := f.updater(func(o *Options) {
		o.ResultFile = result
		o.AutoApply = func() bool { return auto }
	})
	if s := u.Status(); s.AutoApply || s.Result != nil {
		t.Fatalf("%+v", s)
	}
	auto = true
	at := time.Now().UTC().Truncate(time.Second)
	if err := WriteResult(result, ApplyResult{Tag: "v1.1.0", OK: false, Error: "badSignature", At: at}); err != nil {
		t.Fatal(err)
	}
	s := u.Status()
	if !s.AutoApply || s.Result == nil || s.Result.OK || s.Result.Error != "badSignature" || s.Result.Tag != "v1.1.0" || !u.AutoApplies() {
		t.Fatalf("%+v", s)
	}
	os.WriteFile(result, []byte("garbage"), 0o644)
	if ReadResult(result) != nil {
		t.Fatal("an unreadable result is no result")
	}
	if ReadResult(filepath.Join(t.TempDir(), "none")) != nil {
		t.Fatal("a missing file is no result")
	}
}

func TestCheckStageDirRefusesLinks(t *testing.T) {
	data := t.TempDir()
	if err := CheckStageDir(data); !errors.Is(err, ErrNothingStaged) {
		t.Fatalf("nothing staged: %v", err)
	}
	os.MkdirAll(filepath.Join(data, "update", "pending"), 0o700)
	if err := CheckStageDir(data); err != nil {
		t.Fatalf("a plain directory is fine: %v", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	elsewhere := t.TempDir()
	os.MkdirAll(filepath.Join(elsewhere, "pending"), 0o700)
	os.RemoveAll(filepath.Join(data, "update"))
	if err := os.Symlink(elsewhere, filepath.Join(data, "update")); err != nil {
		t.Fatal(err)
	}
	if err := CheckStageDir(data); !errors.Is(err, ErrBadArchive) {
		t.Fatalf("a linked directory must be refused: %v", err)
	}
}
