package vmware

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const screenTimeout = 15 * time.Second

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

// SetScreen asks the guest of a running machine to change its resolution. VMware's VNC server has
// no such request, so this goes through VMware Tools. Codes: unsupported (no vmcli), noTools (the
// guest cannot do it, or not yet), screenFailed.
func (c *Client) SetScreen(ctx context.Context, vmxPath string, width, height int) string {
	program := c.vmcli()
	if program == "" {
		return "unsupported"
	}
	ctx, cancel := context.WithTimeout(ctx, screenTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, program, vmxPath, "MKS", "SetGuestResolution", strconv.Itoa(width), strconv.Itoa(height)).CombinedOutput()
	if err == nil {
		return ""
	}
	// Its message depends on the language of the system; what the guest reports does not.
	state, asked := exec.CommandContext(ctx, program, vmxPath, "Tools", "Query").Output()
	if asked == nil && !strings.Contains(string(state), "resolutionSet: true") {
		return "noTools"
	}
	slog.Warn("set guest resolution", "vm", vmxPath, "size", fmt.Sprintf("%dx%d", width, height), "cause", fmt.Sprintf("%v %s", err, strings.TrimSpace(string(output))))
	return "screenFailed"
}
