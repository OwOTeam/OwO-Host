package vmware

import (
	"bytes"
	"context"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// vmcli is Workstation's newer command line; it sits beside vmrun and is missing in old versions.
func (c *Client) vmcli() string {
	if c.VMRun == "" {
		return ""
	}
	dir, file := filepath.Split(c.VMRun)
	program, err := exec.LookPath(dir + "vmcli" + filepath.Ext(file))
	if err != nil {
		return ""
	}
	return program
}

// toolsState is what vmcli says about VMware Tools in a running machine: lines of "name: value".
// ok is false when it cannot be asked.
func (c *Client) toolsState(ctx context.Context, vmxPath string) (state string, ok bool) {
	program := c.vmcli()
	if program == "" {
		return "", false
	}
	output, err := exec.CommandContext(ctx, program, vmxPath, "Tools", "Query").Output()
	return string(output), err == nil
}

// How long the installer disc may take to get into the drive, it takes about 3 seconds; and how
// long vmrun may take to fail when there is no vmcli to ask.
var discLimit, discGuess = 30 * time.Second, 10 * time.Second

// InstallTools puts the VMware Tools installer into a running guest's CD drive. vmrun would wait
// until someone has run the installer in the guest, so it is ended once the disc is in. VMware
// changes the disc back after the installation by itself.
func (c *Client) InstallTools(ctx context.Context, vmxPath string) string {
	if c.VMRun == "" {
		return "unsupported"
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var output bytes.Buffer
	command := exec.CommandContext(ctx, c.VMRun, "-T", "ws", "installTools", vmxPath)
	command.Stdout, command.Stderr = &output, &output
	ended := make(chan error, 1)
	go func() { ended <- command.Run() }()

	canAsk := c.vmcli() != ""
	limit := discLimit
	if !canAsk {
		limit = discGuess
	}
	timeout := time.After(limit)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case err := <-ended:
			if err != nil {
				slog.Warn("install VMware Tools", "vm", vmxPath, "error", err, "cause", strings.TrimSpace(output.String()))
				return "upstreamError"
			}
			return ""
		case <-tick.C:
			if state, _ := c.toolsState(ctx, vmxPath); strings.Contains(state, "installStatus: inserted") {
				return ""
			}
		case <-timeout:
			if canAsk {
				slog.Warn("install VMware Tools", "vm", vmxPath, "error", "the disc did not get into the drive in time")
				return "upstreamError"
			}
			return "" // vmrun has not failed, so it is waiting for the user
		}
	}
}
