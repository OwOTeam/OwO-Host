package netcfg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInterfacesOnANetworkCard(t *testing.T) {
	sys := t.TempDir()
	for _, dir := range []string{"eno1/device", "br0/lower_eno1", "br0.5/lower_br0", "vmnet8", "docker0/lower_veth1", "veth1", "wg0"} {
		if err := os.MkdirAll(filepath.Join(sys, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{"eno1": true, "br0": true, "br0.5": true, "vmnet8": false, "docker0": false, "wg0": false, "gone": false} {
		if onCard(sys, name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
}
