package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type pending struct {
	Tag     string `json:"tag"`
	Archive string `json:"archive"`
}

func readPending(dir string) (pending, error) {
	var p pending
	raw, err := readRegular(filepath.Join(dir, "release.json"), 4<<10)
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal(raw, &p)
}

// Install downloads and verifies the latest release, then replaces the program when this
// process may write beside it. It returns whether the replacement happened; when it did not,
// the verified download waits in the data directory for `owohost apply-update`.
func (u *Updater) Install(ctx context.Context, tag string) (replaced bool, err error) {
	u.mu.Lock()
	switch {
	case u.busy:
		u.mu.Unlock()
		return false, ErrBusy
	case u.latest == nil || u.latest.Tag != tag || !Newer(Version, tag):
		u.mu.Unlock()
		return false, ErrStale
	case u.blockedLocked(u.latest) != BlockedNotUpdate:
		u.mu.Unlock()
		return false, ErrBlocked
	}
	u.busy = true
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		u.busy = false
		u.mu.Unlock()
	}()

	if err := u.stage(ctx, tag); err != nil {
		return false, err
	}
	if !u.o.CanReplace(u.o.Exe) {
		return false, nil
	}
	if _, err := Apply(u.stageDir(), u.o.Exe, u.o.Keys, u.o.GOOS, u.o.Verify); err != nil {
		return false, err
	}
	return true, nil
}

// stage downloads the archive, the checksum list and its signature into one fresh directory.
func (u *Updater) stage(ctx context.Context, tag string) error {
	name := u.archiveName(tag)
	u.mu.Lock()
	archive, okA := u.asset(name)
	sums, okS := u.asset(sumsName)
	sig, okG := u.asset(sigName)
	u.mu.Unlock()
	if !okA || !okS || !okG {
		return ErrBlocked
	}
	sumsData, err := u.get(ctx, sums.URL, 64<<10)
	if err != nil {
		return err
	}
	sigData, err := u.get(ctx, sig.URL, 4<<10)
	if err != nil {
		return err
	}
	if err := verifySignature(u.o.Keys, sumsData, sigData); err != nil {
		return err
	}
	want, err := checksumFor(sumsData, name)
	if err != nil {
		return err
	}
	root := filepath.Join(u.o.DataDir, "update")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root, "download-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := u.download(ctx, archive.URL, filepath.Join(tmp, name), want); err != nil {
		return err
	}
	meta, _ := json.Marshal(pending{Tag: tag, Archive: name})
	for file, data := range map[string][]byte{sumsName: sumsData, sigName: sigData, "release.json": meta} {
		if err := os.WriteFile(filepath.Join(tmp, file), data, 0o600); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(u.stageDir()); err != nil {
		return err
	}
	return os.Rename(tmp, u.stageDir())
}

// download streams the archive to disk while hashing it, and keeps it only if the hash matches.
func (u *Updater) download(ctx context.Context, address, dest, want string) error {
	body, err := u.open(ctx, address)
	if err != nil {
		return err
	}
	defer body.Close()
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(body, maxArchive+1))
	if err != nil || n > maxArchive {
		return ErrDownload
	}
	if hex.EncodeToString(hash.Sum(nil)) != want {
		return ErrHashMismatch
	}
	return nil
}

// program is one of the programs an update replaces.
type program struct {
	name string // as it is called in the archive and in its version output
	path string
}

// programs lists the panel and, when it is installed beside it, owohostctl: updated apart, the
// command line tool would stay at the version that was once installed.
func programs(exe string) []program {
	list := []program{{"owohost", exe}}
	ctl := filepath.Join(filepath.Dir(exe), "owohostctl")
	if strings.EqualFold(filepath.Ext(exe), ".exe") {
		ctl += ".exe"
	}
	if _, err := os.Stat(ctl); err == nil {
		list = append(list, program{"owohostctl", ctl})
	}
	return list
}

// swapIn puts path+".new" in place of path and keeps the old program as path+".previous".
func swapIn(path string) error {
	previous := path + ".previous"
	if err := os.Rename(path, previous); err != nil {
		// On Windows owohostctl supervises the panel, so an earlier update may have left it running
		// from .previous. A running program cannot be overwritten there, but it can be renamed.
		if err := setAside(previous); err != nil {
			return err
		}
		if err := os.Rename(path, previous); err != nil {
			return err
		}
	}
	if err := os.Rename(path+".new", path); err != nil {
		os.Rename(previous, path) // put the old program back
		return err
	}
	return nil
}

// setAside frees the name of a program that is still running, and removes those set aside earlier
// that no longer are.
func setAside(path string) error {
	old, _ := filepath.Glob(path + ".old-*")
	for _, f := range old {
		os.Remove(f)
	}
	return os.Rename(path, fmt.Sprintf("%s.old-%d", path, time.Now().UnixNano()))
}

// Apply checks a staged download again, then swaps in the new exe, and owohostctl when it is
// beside it, and keeps the old programs with ".previous" added to their names. It trusts nothing in the staging directory: the signature, the hash and
// the file name are all verified here, so a tampered staging directory is refused.
func Apply(stageDir, exe string, keys []ed25519.PublicKey, goos string, verify func(path, program, tag string) error) (string, error) {
	p, err := readPending(stageDir)
	if err != nil {
		return "", ErrNothingStaged
	}
	sums, err := readRegular(filepath.Join(stageDir, sumsName), 64<<10)
	if err != nil {
		return "", ErrBadChecksums
	}
	sig, err := readRegular(filepath.Join(stageDir, sigName), 4<<10)
	if err != nil {
		return "", ErrBadSignature
	}
	if err := verifySignature(keys, sums, sig); err != nil {
		return "", err
	}
	want, err := checksumFor(sums, p.Archive)
	if err != nil {
		return "", err
	}
	// The tag in release.json is not signed, but the archive name is (it is in the signed list)
	// and contains the tag. Insisting on the exact name makes the tag as trustworthy as the signature.
	ext := "tar.gz"
	if goos == "windows" {
		ext = "zip"
	}
	if p.Archive != fmt.Sprintf("owo-host-%s-%s-x64.%s", p.Tag, goos, ext) {
		return "", ErrBadArchive
	}
	// An old release is validly signed too: never go backwards by way of this path.
	if !Newer(Version, p.Tag) {
		return "", ErrNotNewer
	}
	archive, err := readRegular(filepath.Join(stageDir, p.Archive), maxArchive)
	if err != nil {
		return "", ErrBadArchive
	}
	if sum := sha256.Sum256(archive); hex.EncodeToString(sum[:]) != want {
		return "", ErrHashMismatch
	}
	folder := fmt.Sprintf("owo-host-%s-%s-x64/", p.Tag, goos)
	list := programs(exe)
	defer func() {
		for _, x := range list {
			os.Remove(x.path + ".new") // gone already when it was swapped in
		}
	}()
	// Every program must be in the archive and report the right version before any is replaced.
	for _, x := range list {
		inner := folder + x.name
		if goos == "windows" {
			inner += ".exe"
		}
		if err := extractOne(archive, p.Archive, inner, x.path+".new"); err != nil {
			return "", err
		}
		if err := verify(x.path+".new", x.name, p.Tag); err != nil {
			return "", err
		}
	}
	for i, x := range list {
		if err := swapIn(x.path); err != nil {
			for _, done := range list[:i] {
				os.Rename(done.path, done.path+".new")
				os.Rename(done.path+".previous", done.path)
			}
			return "", err
		}
	}
	ClearStaged(stageDir)
	return p.Tag, nil
}

// readRegular reads a plain file of at most limit bytes. A symbolic link or anything else is
// refused: when a privileged helper reads a directory that an unprivileged user can write to,
// a link could point it at any file on the system.
func readRegular(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, ErrBadArchive
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, ErrBadArchive // swapped between the check and the open
	}
	return io.ReadAll(io.LimitReader(f, limit+1))
}

// ClearStaged removes the files a download leaves, and only those. It never follows links and
// never deletes a directory tree, because the directory may be writable by someone else.
func ClearStaged(dir string) {
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		known := name == "release.json" || name == sumsName || name == sigName || strings.HasPrefix(name, "owo-host-")
		if info, err := e.Info(); err == nil && !info.IsDir() && known {
			os.Remove(filepath.Join(dir, name))
		}
	}
	os.Remove(dir) // only succeeds when it is empty
}

// CheckStageDir refuses a staging directory that is reached through a symbolic link. A helper
// running as root must not be steered by a directory the panel's user can rearrange.
func CheckStageDir(dataDir string) error {
	root, err := filepath.EvalSymlinks(dataDir)
	if err != nil {
		return ErrNothingStaged
	}
	want := filepath.Join(root, "update", "pending")
	got, err := filepath.EvalSymlinks(want)
	if err != nil {
		return ErrNothingStaged
	}
	if got != want {
		return ErrBadArchive
	}
	return nil
}

// extractOne copies exactly one named file out of a zip or tar.gz, never trusting other paths.
func extractOne(archive []byte, archiveName, inner, dest string) error {
	var src io.Reader
	var size int64
	if filepath.Ext(archiveName) == ".zip" {
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return ErrBadArchive
		}
		for _, f := range zr.File {
			if f.Name == inner && f.FileInfo().Mode().IsRegular() {
				rc, err := f.Open()
				if err != nil {
					return ErrBadArchive
				}
				defer rc.Close()
				src, size = rc, int64(f.UncompressedSize64)
				break
			}
		}
	} else {
		gz, err := gzip.NewReader(bytes.NewReader(archive))
		if err != nil {
			return ErrBadArchive
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return ErrBadArchive
			}
			if h.Name == inner && h.Typeflag == tar.TypeReg {
				src, size = tr, h.Size
				break
			}
		}
	}
	if src == nil || size <= 0 || size > maxArchive {
		return ErrBadArchive
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(src, size+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil || n != size {
		return ErrBadArchive
	}
	return nil
}

// Rollback swaps the program with its saved previous version. Run it again to go forward.
// owohostctl goes along only when its previous version belongs to the panel's: it may have been
// installed separately, and then its .previous is from another release.
func Rollback(exe string) error {
	if _, err := os.Stat(exe + ".previous"); err != nil {
		return ErrNoPrevious
	}
	list := programs(exe)
	tag := versionOf(exe+".previous", "owohost")
	if len(list) > 1 && (tag == "" || versionOf(list[1].path+".previous", list[1].name) != tag) {
		list = list[:1]
	}
	for i, x := range list {
		if err := swapPrevious(x.path); err != nil {
			for _, done := range list[:i] {
				swapPrevious(done.path)
			}
			return err
		}
	}
	return nil
}

func swapPrevious(path string) error {
	previous, swap := path+".previous", path+".swap"
	if err := os.Rename(path, swap); err != nil {
		return err
	}
	if err := os.Rename(previous, path); err != nil {
		os.Rename(swap, path)
		return err
	}
	return os.Rename(swap, previous)
}

// Staged reports the tag waiting in dataDir, for the apply-update command.
func Staged(dataDir string) (string, error) {
	p, err := readPending(filepath.Join(dataDir, "update", "pending"))
	return p.Tag, err
}

// StagedDir is where Install leaves a verified download.
func StagedDir(dataDir string) string { return filepath.Join(dataDir, "update", "pending") }

// DefaultKeys returns the keys compiled into this program.
func DefaultKeys() []ed25519.PublicKey { return decodeKeys(trustedKeys) }

// RunVersion is the default check that a new program reports the expected version.
func RunVersion(path, program, tag string) error { return runVersion(path, program, tag) }
