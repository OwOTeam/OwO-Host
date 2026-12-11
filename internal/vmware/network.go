package vmware

import (
	"context"
	"net/url"
)

// Network adapters are configuration. The guest IP is a separate, optional reading.
type Adapter struct {
	Index int    `json:"index"`
	Type  string `json:"type"`
	VMnet string `json:"vmnet"`
	MAC   string `json:"macAddress"`
}
type Network struct {
	Adapters     []Adapter `json:"adapters"`
	AdapterError string    `json:"adapterError,omitempty"`
	IP           string    `json:"ip,omitempty"`
	IPError      string    `json:"ipError,omitempty"`
}

func (c *Client) Network(ctx context.Context, id string) Network {
	route := "/api/vms/" + url.PathEscape(id)
	var config struct {
		NICs []Adapter `json:"nics"`
	}
	var guest struct {
		IP string `json:"ip"`
	}
	result := Network{AdapterError: c.get(ctx, route+"/nic", &config)}
	if result.AdapterError == "" && config.NICs == nil {
		result.AdapterError = "invalid"
	}
	result.Adapters = config.NICs
	switch status := c.get(ctx, route+"/ip", &guest); status {
	case "":
		result.IP = guest.IP
	case "noIP": // an empty IP already says the guest reported none
	default:
		result.IPError = status
	}
	return result
}
