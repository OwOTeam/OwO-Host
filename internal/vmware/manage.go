package vmware

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"owovm/internal/manage"
)

const (
	toolTimeout = 10 * time.Minute
	// Snapshots of a running machine write its memory: 8 GiB has taken 12 minutes on a spinning disk.
	// Killing vmrun early reports a failure for a snapshot VMware then finishes anyway.
	snapshotTimeout = time.Hour
)

// vmrun runs one vmrun command. A missing executable is "unsupported", a failed command "upstreamError".
func (c *Client) vmrun(ctx context.Context, args ...string) (string, string) {
	if c.VMRun == "" {
		return "", "unsupported"
	}
	limit := toolTimeout
	if (strings.Contains(strings.ToLower(args[0]), "snapshot") && args[0] != "listSnapshots") || args[0] == "clone" {
		limit = snapshotTimeout
	}
	return runTool(ctx, limit, c.VMRun, append([]string{"-T", "ws"}, args...))
}

func runTool(ctx context.Context, limit time.Duration, program string, args []string) (string, string) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	output, err := exec.CommandContext(ctx, program, args...).CombinedOutput()
	if err != nil {
		command := args[0]
		if command == "-T" && len(args) > 2 {
			command = args[2] // vmrun -T ws <command>
		}
		slog.Warn("vmware tool failed", "tool", program, "command", command, "cause", fmt.Sprintf("%v %s", err, strings.TrimSpace(string(output))))
		return "", "upstreamError"
	}
	return string(output), ""
}

// Register adds a machine that already has a .vmx file to vmrest's library.
func (c *Client) Register(ctx context.Context, name, vmxPath string) (string, string) {
	body, _ := json.Marshal(map[string]string{"name": name, "path": vmxPath})
	var registered struct{ ID string }
	code, cause := c.fetch(ctx, c.writer, "POST", "/api/vms/registration", bytes.NewReader(body), &registered)
	if code != "" {
		slog.Warn("vmrest register failed", "cause", cause)
		return "", code
	}
	if registered.ID == "" {
		return "", "invalid"
	}
	return registered.ID, ""
}

// Delete removes the machine from the library and from disk.
func (c *Client) Delete(ctx context.Context, id string) string {
	code, cause := c.fetch(ctx, c.writer, "DELETE", "/api/vms/"+url.PathEscape(id), nil, nil)
	if code != "" {
		slog.Warn("vmrest delete failed", "cause", cause)
	}
	return code
}

func (c *Client) diskTool(ctx context.Context, args ...string) string {
	if c.VDiskManager == "" {
		return "unsupported"
	}
	_, code := runTool(ctx, toolTimeout, c.VDiskManager, args)
	return code
}

// CreateDisk makes a growable single-file disk of gib GiB.
func (c *Client) CreateDisk(ctx context.Context, file string, gib int) string {
	return c.diskTool(ctx, "-c", "-s", fmt.Sprintf("%dGB", gib), "-a", "lsilogic", "-t", "0", file)
}

func (c *Client) GrowDisk(ctx context.Context, file string, gib int) string {
	return c.diskTool(ctx, "-x", fmt.Sprintf("%dGB", gib), file)
}

func (c *Client) Snapshots(ctx context.Context, vmxPath string) ([]manage.Snapshot, string) {
	out, code := c.vmrun(ctx, "listSnapshots", vmxPath, "showTree")
	if code != "" {
		return nil, code
	}
	return parseSnapshots(out), ""
}

func (c *Client) TakeSnapshot(ctx context.Context, vmxPath, name string) string {
	_, code := c.vmrun(ctx, "snapshot", vmxPath, name)
	return code
}

func (c *Client) RevertSnapshot(ctx context.Context, vmxPath, name string) string {
	_, code := c.vmrun(ctx, "revertToSnapshot", vmxPath, name)
	return code
}

func (c *Client) DeleteSnapshot(ctx context.Context, vmxPath, name string) string {
	_, code := c.vmrun(ctx, "deleteSnapshot", vmxPath, name)
	return code
}

// parseSnapshots reads `vmrun listSnapshots <vmx> showTree`: a "Total snapshots: N" line, then N names,
// one per line, indented under their parent. The indent width is not fixed, so depth is the number of
// open parents. vmrun on Linux prints library warnings before the count; they are not snapshots.
func parseSnapshots(output string) []manage.Snapshot {
	var list []manage.Snapshot
	var indents []int
	want := -1
	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		name := strings.TrimSpace(line)
		if count, found := strings.CutPrefix(name, "Total snapshots:"); found {
			want, _ = strconv.Atoi(strings.TrimSpace(count))
			continue
		}
		if want < 0 || len(list) == want || name == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		for len(indents) > 0 && indents[len(indents)-1] >= indent {
			indents = indents[:len(indents)-1]
		}
		list = append(list, manage.Snapshot{Name: name, Depth: len(indents)})
		indents = append(indents, indent)
	}
	return list
}

// Clone copies a machine with vmrun; the copy keeps the source's hardware and gets name as its display name.
func (c *Client) Clone(ctx context.Context, src, dst string, linked bool, snapshot, name string) string {
	kind := "full"
	if linked {
		kind = "linked"
	}
	args := []string{"clone", src, dst, kind}
	if snapshot != "" {
		args = append(args, "-snapshot="+snapshot)
	}
	_, code := c.vmrun(ctx, append(args, "-cloneName="+name)...)
	return code
}

// Unregister takes a machine out of Workstation's library file and keeps its files; vmrest has
// no such operation, only one that deletes them.
func (c *Client) Unregister(_ context.Context, vmxPath string) string {
	if c.Library == "" {
		return "unsupported"
	}
	return unregister(c.Library, vmxPath)
}
