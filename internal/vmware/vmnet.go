package vmware

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
)

// VMnet is one of Workstation's virtual networks, as vmrest reports it.
type VMnet struct {
	Name   string `json:"name"`
	Type   string `json:"type"` // bridged, nat or hostOnly
	DHCP   string `json:"dhcp"`
	Subnet string `json:"subnet"`
	Mask   string `json:"mask"`
}

// PortForward sends a host port of a NAT network to a guest.
type PortForward struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Desc     string `json:"desc"`
	Guest    struct {
		IP   string `json:"ip"`
		Port int    `json:"port"`
	} `json:"guest"`
}

var vmnetID = regexp.MustCompile(`^vmnet\d{1,3}$`)

// ValidVMnet keeps a network name safe in a vmrest route.
func ValidVMnet(name string) bool { return vmnetID.MatchString(name) }

func (c *Client) VMnets(ctx context.Context) ([]VMnet, string) {
	var answer struct {
		VMnets []VMnet `json:"vmnets"`
	}
	if code := c.get(ctx, "/api/vmnet", &answer); code != "" {
		return nil, code
	}
	if answer.VMnets == nil {
		answer.VMnets = []VMnet{}
	}
	return answer.VMnets, ""
}

func (c *Client) PortForwards(ctx context.Context, vmnet string) ([]PortForward, string) {
	if !ValidVMnet(vmnet) {
		return nil, "invalid"
	}
	var answer struct {
		Forwards []PortForward `json:"port_forwardings"`
	}
	if code := c.get(ctx, "/api/vmnet/"+vmnet+"/portforward", &answer); code != "" {
		return nil, code
	}
	if answer.Forwards == nil {
		answer.Forwards = []PortForward{}
	}
	return answer.Forwards, ""
}

func forwardRoute(vmnet, protocol string, port int) string {
	return "/api/vmnet/" + vmnet + "/portforward/" + protocol + "/" + strconv.Itoa(port)
}

// SetPortForward adds or replaces the forward of a host port.
func (c *Client) SetPortForward(ctx context.Context, vmnet, protocol string, port int, guestIP string, guestPort int, desc string) string {
	body, _ := json.Marshal(map[string]any{"guestIp": guestIP, "guestPort": guestPort, "desc": desc})
	code, cause := c.fetch(ctx, c.writer, "PUT", forwardRoute(vmnet, protocol, port), bytes.NewReader(body), nil)
	if code != "" {
		slog.Warn("vmrest port forward failed", "vmnet", vmnet, "cause", cause)
	}
	return code
}

func (c *Client) DeletePortForward(ctx context.Context, vmnet, protocol string, port int) string {
	code, cause := c.fetch(ctx, c.writer, "DELETE", forwardRoute(vmnet, protocol, port), nil, nil)
	if code != "" {
		slog.Warn("vmrest port forward delete failed", "vmnet", vmnet, "cause", cause)
	}
	return code
}

// MACToIP asks a network's DHCP server which address it gave a MAC.
func (c *Client) MACToIP(ctx context.Context, vmnet, mac string) (string, string) {
	var answer struct {
		IP string `json:"ip"`
	}
	code := c.get(ctx, "/api/vmnet/"+vmnet+"/mactoip/"+url.PathEscape(mac), &answer)
	return answer.IP, code
}

// Upgrade raises the machine's virtual hardware to what this Workstation supports.
func (c *Client) Upgrade(ctx context.Context, vmxPath string) string {
	_, code := c.vmrun(ctx, "upgradevm", vmxPath)
	return code
}

// InstallTools mounts the VMware Tools installer in a running guest.
func (c *Client) InstallTools(ctx context.Context, vmxPath string) string {
	_, code := c.vmrun(ctx, "installTools", vmxPath)
	return code
}

// Defragment and Shrink tidy one virtual disk; shrinking needs a stopped machine without snapshots.
func (c *Client) Defragment(ctx context.Context, file string) string {
	return c.diskTool(ctx, "-d", file)
}
func (c *Client) Shrink(ctx context.Context, file string) string { return c.diskTool(ctx, "-k", file) }
