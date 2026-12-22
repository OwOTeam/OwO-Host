package main

import (
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"owohost/internal/update"
)

// errRestartRequested ends the program with exit status 75, which owohostctl's supervisor on
// Windows takes as "start me again now". It is used instead of relaunching when owohostctl runs us.
var errRestartRequested = errors.New("restart requested")

// programFile is read before anything can replace the program.
var programFile = executablePath()

// executablePath is the program file on disk, resolved once at start. After an update
// replaces it, /proc/self/exe no longer names the right file.
func executablePath() string {
	exe, err := os.Executable()
	if err != nil {
		return os.Args[0]
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return resolved
	}
	return exe
}

// applyUpdate installs a download the panel verified but was not allowed to install itself,
// the case for the systemd service, whose program file belongs to root. With -auto it is what the
// root-owned systemd unit runs: it reports through a file only root can write, removes the
// staged files either way, and exits non-zero on failure so the unit does not restart the panel.
func applyUpdate(args []string) error {
	flags := flag.NewFlagSet("apply-update", flag.ExitOnError)
	dir := flags.String("data", defaultDataDir(), "directory the panel stored the download in")
	exe := flags.String("exe", executablePath(), "program file to replace")
	auto := flags.Bool("auto", false, "unattended mode for the system service")
	result := flags.String("result", update.DefaultResultFile, "where -auto reports how it went")
	flags.Parse(args)
	stage := update.StagedDir(*dir)
	if *auto {
		return applyUnattended(*dir, stage, *exe, *result)
	}
	tag, err := update.Apply(stage, *exe, update.DefaultKeys(), runtime.GOOS, update.RunVersion)
	if err != nil {
		return fmt.Errorf("apply update: %w", err)
	}
	fmt.Println("Updated to", tag+". Restart owohost-admin (Linux), then the panel; the old program is kept as", *exe+".previous")
	return nil
}

func applyUnattended(dataDir, stage, exe, resultFile string) error {
	tag, _ := update.Staged(dataDir)
	report := func(err error) error {
		r := update.ApplyResult{Tag: tag, OK: err == nil, At: time.Now().UTC()}
		if err != nil {
			var code update.Error
			if !errors.As(err, &code) {
				code = "failed"
			}
			r.Error = string(code)
			slog.Error("unattended update failed", "tag", tag, "error", err)
		} else {
			slog.Info("unattended update installed", "tag", tag)
		}
		if werr := update.WriteResult(resultFile, r); werr != nil {
			slog.Error("write result", "error", werr)
		}
		return err
	}
	if err := update.CheckStageDir(dataDir); err != nil {
		return report(err)
	}
	applied, err := update.Apply(stage, exe, update.DefaultKeys(), runtime.GOOS, update.RunVersion)
	if err != nil {
		update.ClearStaged(stage) // do not try the same bad download again and again
		return report(err)
	}
	tag = applied
	return report(nil)
}

func rollbackUpdate(args []string) error {
	flags := flag.NewFlagSet("rollback", flag.ExitOnError)
	exe := flags.String("exe", executablePath(), "program file to swap with its .previous copy")
	flags.Parse(args)
	if err := update.Rollback(*exe); err != nil {
		return fmt.Errorf("rollback: %w", err)
	}
	fmt.Println("Swapped with the previous program. Restart owohost-admin (Linux), then the panel.")
	return nil
}
