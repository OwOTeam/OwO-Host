package vmware

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"owovm/internal/inventory"
)

// vmrest answers a power change only after VMware has finished it.
const powerTimeout = 2 * time.Minute

func (c *Client) PowerState(ctx context.Context, id string) (string, string) {
	var state powerState
	code := c.get(ctx, "/api/vms/"+url.PathEscape(id)+"/power", &state)
	return state.Power, code
}

// Power changes the state through vmrest. Restart has no vmrest operation and uses vmrun.
func (c *Client) Power(ctx context.Context, m inventory.Machine, action string) string {
	ctx, cancel := context.WithTimeout(ctx, powerTimeout)
	defer cancel()
	if action == "restart" {
		return c.restart(ctx, m.Path)
	}
	route := "/api/vms/" + url.PathEscape(m.ID) + "/power"
	var state powerState
	code, cause := c.fetch(ctx, c.writer, "PUT", route, strings.NewReader(action), &state)
	if code != "" {
		slog.Warn("vmrest power failed", "route", route, "action", action, "cause", cause)
	}
	return code
}

func (c *Client) restart(ctx context.Context, vmx string) string {
	if c.VMRun == "" {
		return "unsupported"
	}
	output, err := exec.CommandContext(ctx, c.VMRun, "-T", "ws", "reset", vmx, "soft").CombinedOutput()
	if err != nil {
		slog.Warn("vmrun reset failed", "vmx", vmx, "cause", fmt.Sprintf("%v %s", err, strings.TrimSpace(string(output))))
		return "upstreamError"
	}
	return ""
}
