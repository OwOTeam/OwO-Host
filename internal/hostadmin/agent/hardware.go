package agent

import (
	"net/http"
	"os"

	"owohost/internal/devices"
)

// smbios gives the panel the firmware table, which only root may read on Linux. It answers with
// the parsed parts the device page shows, so serial numbers and UUIDs never leave the helper.
func (a *Agent) smbios(*http.Request) (any, error) {
	data, err := os.ReadFile(a.Paths.SMBIOS)
	if err != nil {
		return nil, err
	}
	return devices.ParseSMBIOS(data), nil
}
