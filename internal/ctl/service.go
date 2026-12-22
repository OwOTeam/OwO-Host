package ctl

import (
	"context"
	"io"
)

// Paths are where one installation keeps its files.
type Paths struct {
	Binary string // the owohost program
	Data   string // panel data directory: password, certificate, records, notes
	Logs   string // empty when the system journal keeps the logs
	Config string // the file this tool edits
}

type State struct {
	Installed bool
	Enabled   bool // starts by itself at boot or logon
	Running   bool
	PID       int
	Detail    string
}

type InstallOptions struct {
	Config Config
	Binary string   // owohost program to install
	VMUser string   // Linux: the user that owns the virtual machines
	VMDirs []string // Linux: where the virtual machines live
	Start  bool
	// NoAutostart installs without starting at boot or logon. The default is to start automatically.
	NoAutostart bool
}

// Service is the part that differs between systemd on Linux and a scheduled task on Windows.
type Service interface {
	Name() string
	Paths() Paths
	Install(InstallOptions) error
	Uninstall(purge bool) error
	Start() error
	Stop() error
	Restart() error
	// RestartRunning restarts what runs now, so that it uses the installed programs; what is stopped
	// stays stopped.
	RestartRunning() error
	// SetAutostart turns starting at boot (Linux) or at logon (Windows) on or off.
	SetAutostart(on bool) error
	State() (State, error)
	Logs(ctx context.Context, lines int, follow bool, out io.Writer) error
	Load() (Config, error)
	Save(Config) error
	// Upgrade swaps in a new owohost program and keeps the old one as .previous.
	Upgrade(binary string) error
	Rollback() error
	// Migrate moves an installation from before the rename to OwO! Host, using binary as the new
	// program. It reports whether there was one.
	Migrate(binary string, out io.Writer) (bool, error)
}
