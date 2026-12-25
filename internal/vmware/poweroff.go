package vmware

import (
	"context"
	"log/slog"
	"os/exec"
	"strings"
	"time"
)

// How long vmrun or vmcli may take for a question about a running machine.
const askTimeout = 30 * time.Second

// toolsRunning asks vmrun whether VMware Tools answers in a running machine. Codes: "" when it does,
// or when there is no vmrun to ask; noTools; upstreamError. vmcli is not asked: it also reports the
// machine's own firmware as running Tools for a moment after power-on.
func (c *Client) toolsRunning(ctx context.Context, vmxPath string) string {
	if c.VMRun == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	// The state is the last word printed, whatever the exit code: vmrun fails when it is "unknown".
	output, err := exec.CommandContext(ctx, c.VMRun, "-T", "ws", "checkToolsState", vmxPath).Output()
	if words := strings.Fields(string(output)); len(words) > 0 {
		switch words[len(words)-1] {
		case "running":
			return ""
		case "installed", "unknown":
			return "noTools"
		}
	}
	slog.Warn("check VMware Tools", "vm", vmxPath, "error", err, "cause", strings.TrimSpace(string(output)))
	return "upstreamError"
}

// quietToolsHint keeps a machine without Tools from asking, as it powers off or suspends, whether to
// remind about installing them. The question reaches the connection that asked for the power off, nobody can
// answer it there, and the machine then never finishes. With the reminder on, VMware does not ask;
// it shows a note at later power-ons instead, which waits for nobody. vmcli sets this on a running
// machine and VMware writes it to the .vmx; old versions have no vmcli, so this does nothing there.
func (c *Client) quietToolsHint(ctx context.Context, vmxPath string) {
	program := c.vmcli()
	if program == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, program, vmxPath, "ConfigParams", "SetEntry", "tools.remindInstall", "TRUE").CombinedOutput()
	if err != nil {
		slog.Warn("turn on the VMware Tools reminder", "vm", vmxPath, "error", err, "cause", strings.TrimSpace(string(output)))
	}
}
