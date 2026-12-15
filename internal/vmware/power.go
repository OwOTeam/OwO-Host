package vmware

import (
	"context"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"owohost/internal/inventory"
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
	_, code := c.vmrun(ctx, "reset", vmx, "soft")
	return code
}
