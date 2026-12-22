package update

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Error codes shown to the browser.
type Error string

func (e Error) Error() string { return string(e) }

const (
	ErrOffline       Error = "offline"
	ErrRateLimited   Error = "rateLimited"
	ErrBadResponse   Error = "badResponse"
	ErrNoRelease     Error = "noRelease"
	ErrBadSignature  Error = "badSignature"
	ErrBadChecksums  Error = "badChecksums"
	ErrHashMismatch  Error = "hashMismatch"
	ErrBadArchive    Error = "badArchive"
	ErrVerifyFailed  Error = "verifyFailed"
	ErrDownload      Error = "downloadFailed"
	ErrUntrustedURL  Error = "untrustedUrl"
	ErrBlocked       Error = "blocked"
	ErrStale         Error = "stale"
	ErrBusy          Error = "busy"
	ErrNothingStaged Error = "nothingStaged"
	ErrNoPrevious    Error = "noPrevious"
	ErrNotNewer      Error = "notNewer"
)

const (
	DefaultRepo   = "OwOTeam/OwO-Host"
	apiBase       = "https://api.github.com"
	checkEvery    = 6 * time.Hour
	manualEvery   = 15 * time.Second
	maxMetadata   = 1 << 20
	maxArchive    = 100 << 20
	maxNotesRunes = 8000
	sumsName      = "SHA256SUMS.txt"
	sigName       = "SHA256SUMS.txt.sig"
)

// Why a newer version cannot be installed from the page.
const (
	BlockedDev       = "dev"
	BlockedNoKey     = "noKey"
	BlockedPlatform  = "platform"
	BlockedNoAsset   = "noAsset"
	BlockedNoSig     = "noSignature"
	BlockedDisabled  = "disabled"
	BlockedNotUpdate = ""
)

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type release struct {
	Tag        string    `json:"tag_name"`
	Name       string    `json:"name"`
	Notes      string    `json:"body"`
	URL        string    `json:"html_url"`
	Published  time.Time `json:"published_at"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Assets     []Asset   `json:"assets"`
}

// Info is the part of a release the page shows.
type Info struct {
	Tag       string    `json:"tag"`
	Name      string    `json:"name"`
	Notes     string    `json:"notes"`
	URL       string    `json:"url"`
	Published time.Time `json:"publishedAt"`
}

type Status struct {
	SchemaVersion int        `json:"schemaVersion"`
	Current       string     `json:"current"`
	Enabled       bool       `json:"enabled"`
	CheckedAt     *time.Time `json:"checkedAt"`
	Error         string     `json:"error,omitempty"`
	Latest        *Info      `json:"latest"`
	Available     bool       `json:"available"`
	Blocked       string     `json:"blocked,omitempty"`
	Staged        string     `json:"staged,omitempty"`
	ApplyCommand  string     `json:"applyCommand,omitempty"`
	Installing    bool       `json:"installing"`
	// AutoApply is true when a system service installs staged updates, so no command is needed.
	AutoApply bool `json:"autoApply"`
	// Result is how that service's last attempt ended.
	Result *ApplyResult `json:"result,omitempty"`
}

type Options struct {
	Repo     string
	API      string // GitHub API base; tests point it at a local server
	Client   *http.Client
	AllowURL func(*url.URL) bool // which download addresses are acceptable
	DataDir  string              // staged downloads live in DataDir/update
	Exe      string              // the program to replace
	Enabled  bool                // false never contacts GitHub
	Keys     []ed25519.PublicKey // default: the keys compiled into the program
	GOOS     string
	GOARCH   string
	Interval time.Duration
	// Verify runs a new program's `version` command. Tests replace it.
	Verify func(path, program, tag string) error
	// CanReplace says whether this process may overwrite Exe. Tests replace it.
	CanReplace func(exe string) bool
	// AutoApply says whether a system service picks up a staged update on its own.
	AutoApply func() bool
	// ResultFile is where that service reports how it did; empty means it does not.
	ResultFile string
}

type Updater struct {
	o  Options
	mu sync.Mutex

	latest    *release
	checkedAt time.Time
	etag      string
	err       string
	busy      bool
	manual    time.Time
}

func New(o Options) *Updater {
	if o.Repo == "" {
		o.Repo = DefaultRepo
	}
	if o.API == "" {
		o.API = apiBase
	}
	if o.AllowURL == nil {
		o.AllowURL = githubHosts
	}
	if o.Client == nil {
		o.Client = &http.Client{Timeout: 5 * time.Minute}
	}
	o.Client = withRedirectLimit(o.Client, o.AllowURL)
	if o.Keys == nil {
		o.Keys = decodeKeys(trustedKeys)
	}
	if o.GOOS == "" {
		o.GOOS, o.GOARCH = runtime.GOOS, runtime.GOARCH
	}
	if o.Interval <= 0 {
		o.Interval = checkEvery
	}
	if o.Verify == nil {
		o.Verify = runVersion
	}
	if o.CanReplace == nil {
		o.CanReplace = writableNextTo
	}
	if o.AutoApply == nil {
		o.AutoApply = autoApplyInstalled
	}
	if o.ResultFile == "" {
		o.ResultFile = DefaultResultFile
	}
	return &Updater{o: o}
}

// githubHosts accepts only GitHub's own release download addresses.
func githubHosts(u *url.URL) bool {
	if u.Scheme != "https" {
		return false
	}
	switch u.Hostname() {
	case "github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com", "github-releases.githubusercontent.com":
		return true
	}
	return false
}

func withRedirectLimit(c *http.Client, allow func(*url.URL) bool) *http.Client {
	copy := *c
	copy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 || !allow(req.URL) {
			return ErrUntrustedURL
		}
		return nil
	}
	return &copy
}

func (u *Updater) stageDir() string { return filepath.Join(u.o.DataDir, "update", "pending") }
func (u *Updater) archiveName(tag string) string {
	ext := "tar.gz"
	if u.o.GOOS == "windows" {
		ext = "zip"
	}
	return fmt.Sprintf("owo-host-%s-%s-x64.%s", tag, u.o.GOOS, ext)
}

// Status describes what is known now. It never contacts GitHub.
func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := Status{SchemaVersion: 1, Current: Version, Enabled: u.o.Enabled, Error: u.err, Installing: u.busy}
	if !u.checkedAt.IsZero() {
		at := u.checkedAt
		s.CheckedAt = &at
	}
	if r := u.latest; r != nil {
		s.Latest = &Info{r.Tag, r.Name, r.Notes, r.URL, r.Published}
		s.Available = Newer(Version, r.Tag)
		if s.Available {
			s.Blocked = u.blockedLocked(r)
		}
	}
	if staged, err := readPending(u.stageDir()); err == nil && Newer(Version, staged.Tag) {
		s.Staged = staged.Tag
		s.ApplyCommand = fmt.Sprintf("sudo %s apply-update -data %s", u.o.Exe, u.o.DataDir)
	}
	s.AutoApply = u.o.AutoApply()
	s.Result = ReadResult(u.o.ResultFile)
	return s
}

func (u *Updater) blockedLocked(r *release) string {
	has := func(name string) bool {
		return slices.ContainsFunc(r.Assets, func(a Asset) bool { return a.Name == name })
	}
	switch {
	case !u.o.Enabled:
		return BlockedDisabled
	case Version == "dev":
		return BlockedDev
	case u.o.GOARCH != "amd64" || (u.o.GOOS != "windows" && u.o.GOOS != "linux"):
		return BlockedPlatform
	case len(u.o.Keys) == 0:
		return BlockedNoKey
	case !has(u.archiveName(r.Tag)) || !has(sumsName):
		return BlockedNoAsset
	case !has(sigName):
		return BlockedNoSig
	}
	return BlockedNotUpdate
}

func (u *Updater) fail(code Error) {
	u.mu.Lock()
	u.err = string(code)
	u.checkedAt = time.Now().UTC()
	u.mu.Unlock()
}

// AutoApplies reports whether a system service will install what Install leaves staged.
func (u *Updater) AutoApplies() bool { return u.o.AutoApply() }

// Check asks GitHub for the latest stable release.
func (u *Updater) Check(ctx context.Context) error {
	if !u.o.Enabled {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.o.API+"/repos/"+u.o.Repo+"/releases/latest", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "owohost-update-check")
	u.mu.Lock()
	if u.etag != "" {
		req.Header.Set("If-None-Match", u.etag)
	}
	u.mu.Unlock()
	res, err := u.o.Client.Do(req)
	if err != nil {
		u.fail(ErrOffline)
		return ErrOffline
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotModified:
		u.mu.Lock()
		u.err, u.checkedAt = "", time.Now().UTC()
		u.mu.Unlock()
		return nil
	case res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests:
		u.fail(ErrRateLimited)
		return ErrRateLimited
	case res.StatusCode == http.StatusNotFound:
		u.fail(ErrNoRelease)
		return ErrNoRelease
	case res.StatusCode != http.StatusOK:
		u.fail(ErrBadResponse)
		return ErrBadResponse
	}
	var r release
	if err := json.NewDecoder(io.LimitReader(res.Body, maxMetadata)).Decode(&r); err != nil || r.Tag == "" || r.Draft || r.Prerelease {
		u.fail(ErrBadResponse)
		return ErrBadResponse
	}
	if utf8.RuneCountInString(r.Notes) > maxNotesRunes {
		r.Notes = string([]rune(r.Notes)[:maxNotesRunes]) + "…"
	}
	u.mu.Lock()
	u.latest, u.etag, u.err, u.checkedAt = &r, res.Header.Get("ETag"), "", time.Now().UTC()
	u.mu.Unlock()
	return nil
}

// CheckNow is the manual button: it refuses to hammer GitHub. A positive wait means it did not
// ask, and says when it will again.
func (u *Updater) CheckNow(ctx context.Context) (wait time.Duration, err error) {
	u.mu.Lock()
	if since := time.Since(u.manual); since < manualEvery {
		u.mu.Unlock()
		return manualEvery - since, nil
	}
	u.manual = time.Now()
	u.mu.Unlock()
	return 0, u.Check(ctx)
}

func (u *Updater) Run(ctx context.Context) {
	if !u.o.Enabled {
		return
	}
	for ctx.Err() == nil {
		if err := u.Check(ctx); err != nil {
			slog.Warn("update check", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(u.o.Interval):
		}
	}
}

// get downloads one trusted address into memory, at most limit bytes.
func (u *Updater) get(ctx context.Context, address string, limit int64) ([]byte, error) {
	body, err := u.open(ctx, address)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, ErrDownload
	}
	return data, nil
}

func (u *Updater) open(ctx context.Context, address string) (io.ReadCloser, error) {
	parsed, err := url.Parse(address)
	if err != nil || !u.o.AllowURL(parsed) {
		return nil, ErrUntrustedURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrDownload
	}
	req.Header.Set("User-Agent", "owohost-update")
	res, err := u.o.Client.Do(req)
	if err != nil {
		if errors.Is(err, ErrUntrustedURL) {
			return nil, ErrUntrustedURL
		}
		return nil, ErrDownload
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, ErrDownload
	}
	return res.Body, nil
}

func (u *Updater) asset(name string) (Asset, bool) {
	if u.latest == nil {
		return Asset{}, false
	}
	i := slices.IndexFunc(u.latest.Assets, func(a Asset) bool { return a.Name == name })
	if i < 0 {
		return Asset{}, false
	}
	return u.latest.Assets[i], true
}

// runVersion starts a new program once to confirm it is the expected build.
func runVersion(path, program, tag string) error {
	if versionOf(path, program) != tag {
		return ErrVerifyFailed
	}
	return nil
}

// versionOf asks a program for its version, or returns "" when it is not that program or does not run.
func versionOf(path, program string) string {
	// Windows scans a program before its first run, which can take many seconds.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil {
		return ""
	}
	tag, ok := strings.CutPrefix(strings.TrimSpace(string(out)), program+" ")
	if !ok {
		return ""
	}
	return tag
}

// writableNextTo reports whether a file can be created beside exe, which replacing it needs.
func writableNextTo(exe string) bool {
	f, err := os.CreateTemp(filepath.Dir(exe), ".owohost-write-test-*")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}
