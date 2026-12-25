package vmware

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// How much of the end of vmware.log is read. A stuck machine adds some 400 KB an hour.
const promptTail = 8 << 20

// PendingPrompt is the id of the question a machine asked while powering off and still waits on, such
// as msg.tools.toolsImage, or "". VMware has no interface that answers it: it goes away when the
// program that asked for the power off, vmrest, ends.
func (c *Client) PendingPrompt(ctx context.Context, vmxPath string) string {
	file, err := os.Open(filepath.Join(filepath.Dir(vmxPath), "vmware.log"))
	if err != nil {
		return ""
	}
	defer file.Close()
	if info, err := file.Stat(); err == nil && info.Size() > promptTail {
		if _, err := file.Seek(-promptTail, io.SeekEnd); err != nil {
			return ""
		}
	}
	id := pendingPrompt(file)
	// A log may end like this because the machine's process is gone by now.
	if id == "" || !c.running(ctx, vmxPath) {
		return ""
	}
	return id
}

// pendingPrompt reads a vmware.log. Only what comes after the processors stop counts: a question
// asked while the machine runs does not keep it from powering off.
func pendingPrompt(log io.Reader) (id string) {
	stopping := false
	lines := bufio.NewReader(log)
	for {
		line, err := lines.ReadString('\n')
		switch {
		case strings.Contains(line, "Stopping VCPU threads"):
			stopping = true
		case strings.Contains(line, "VMX exit"), strings.Contains(line, "canceling dialogs"),
			strings.Contains(line, "MsgIsAnswered:"), strings.Contains(line, "(no connection)"):
			id = ""
		case stopping:
			for _, kind := range []string{"MsgHint: ", "MsgQuestion: "} {
				if _, asked, ok := strings.Cut(line, kind); ok && !strings.Contains(asked, "reply=") {
					if fields := strings.Fields(asked); len(fields) > 0 {
						id = fields[0]
					}
				}
			}
		}
		if err != nil {
			return id
		}
	}
}

// running tells whether the machine has a process.
func (c *Client) running(ctx context.Context, vmxPath string) bool {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	output, code := c.vmrun(ctx, "list")
	if code != "" {
		return false
	}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == vmxPath || runtime.GOOS == "windows" && strings.EqualFold(filepath.Clean(line), filepath.Clean(vmxPath)) {
			return true
		}
	}
	return false
}

// EndProcess ends the process of a machine that does not finish powering off. Codes: unsupported
// (not on this system), notFound, upstreamError.
func (c *Client) EndProcess(vmxPath string) string {
	code, err := endProcess(vmxPath)
	if err != nil {
		slog.Warn("end the virtual machine's process", "vm", vmxPath, "error", err)
	}
	return code
}
