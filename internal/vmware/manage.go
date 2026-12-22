package vmware

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"owohost/internal/manage"
)

var (
	toolTimeout = 10 * time.Minute
	// Rewriting or copying a large disk on a spinning drive takes hours, and a tool killed halfway may
	// leave a damaged disk: these run until they end.
	noTimeout time.Duration = 0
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
	switch {
	case args[0] == "clone":
		limit = noTimeout
	case strings.Contains(strings.ToLower(args[0]), "snapshot") && args[0] != "listSnapshots":
		limit = snapshotTimeout
	}
	return runTool(ctx, limit, c.VMRun, append([]string{"-T", "ws"}, args...))
}

// runTool runs one of VMware's programs, for at most limit unless that is noTimeout. The output goes
// to a file: a pipe would end with the panel, and the tool, which prints its progress all the time,
// would die of it in the middle of a disk.
func runTool(ctx context.Context, limit time.Duration, program string, args []string) (string, string) {
	if limit != noTimeout {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	log, err := os.CreateTemp("", "owohost-tool-*")
	if err != nil {
		slog.Error("vmware tool output", "error", err)
		return "", "saveFailed"
	}
	os.Remove(log.Name()) // enough on Linux, where a tool that outlives the panel leaves no file
	defer func() {
		log.Close()
		os.Remove(log.Name()) // Windows keeps an open file
	}()
	command := exec.CommandContext(ctx, program, args...)
	command.Stdout, command.Stderr = log, log
	err = command.Run()
	output := tail(log)
	if err != nil {
		command := args[0]
		if command == "-T" && len(args) > 2 {
			command = args[2] // vmrun -T ws <command>
		}
		slog.Warn("vmware tool failed", "tool", program, "command", command, "cause", fmt.Sprintf("%v %s", err, strings.TrimSpace(output[max(0, len(output)-2000):])))
		return "", "upstreamError"
	}
	return output, ""
}

// tail reads the end of what a tool printed, 1 MiB at most: the rest is progress.
func tail(log *os.File) string {
	const most = 1 << 20
	end, err := log.Seek(0, io.SeekEnd)
	if err == nil {
		_, err = log.Seek(max(0, end-most), io.SeekStart)
	}
	if err != nil {
		return ""
	}
	output, _ := io.ReadAll(io.LimitReader(log, most))
	return string(output)
}

// Register adds a machine that already has a .vmx file to vmrest's library.
func (c *Client) Register(ctx context.Context, name, vmxPath string) (string, string) {
	body, _ := json.Marshal(map[string]string{"name": name, "path": vmxPath})
	var registered struct{ ID string }
	code, cause := c.fetch(ctx, c.writer, "POST", "/api/vms/registration", bytes.NewReader(body), &registered)
	if code == "upstreamError" && c.startInventory() {
		code, cause = c.fetch(ctx, c.writer, "POST", "/api/vms/registration", bytes.NewReader(body), &registered)
	}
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

func (c *Client) diskTool(ctx context.Context, limit time.Duration, args ...string) string {
	if c.VDiskManager == "" {
		return "unsupported"
	}
	_, code := runTool(ctx, limit, c.VDiskManager, args)
	return code
}

// CreateDisk makes a growable single-file disk of gib GiB.
func (c *Client) CreateDisk(ctx context.Context, file string, gib int) string {
	return c.diskTool(ctx, toolTimeout, "-c", "-s", fmt.Sprintf("%dGB", gib), "-a", "lsilogic", "-t", "0", file)
}

func (c *Client) GrowDisk(ctx context.Context, file string, gib int) string {
	return c.diskTool(ctx, noTimeout, "-x", fmt.Sprintf("%dGB", gib), file)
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
