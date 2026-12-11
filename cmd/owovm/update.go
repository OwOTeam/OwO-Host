package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"owovm/internal/update"
)

// errRestartRequested ends the program with exit status 75, which owovmctl's supervisor on
// Windows takes as "start me again now". It is used instead of relaunching when owovmctl runs us.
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
// the case for the systemd service, whose program file belongs to root.
func applyUpdate(args []string) error {
	flags := flag.NewFlagSet("apply-update", flag.ExitOnError)
	dir := flags.String("data", defaultDataDir(), "directory the panel stored the download in")
	exe := flags.String("exe", executablePath(), "program file to replace")
	flags.Parse(args)
	tag, err := update.Apply(update.StagedDir(*dir), *exe, update.DefaultKeys(), runtime.GOOS, update.RunVersion)
	if err != nil {
		return fmt.Errorf("apply update: %w", err)
	}
	fmt.Println("Updated to", tag+". Restart the panel; the old program is kept as", *exe+".previous")
	return nil
}

func rollbackUpdate(args []string) error {
	flags := flag.NewFlagSet("rollback", flag.ExitOnError)
	exe := flags.String("exe", executablePath(), "program file to swap with its .previous copy")
	flags.Parse(args)
	if err := update.Rollback(*exe); err != nil {
		return fmt.Errorf("rollback: %w", err)
	}
	fmt.Println("Swapped with the previous program. Restart the panel.")
	return nil
}
