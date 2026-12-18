package agent

import (
	"net/http/httptest"
	"testing"

	"owohost/internal/hostadmin"
)

func TestCockpitInstallsWithoutRecommendsAndStartsTheSocket(t *testing.T) {
	a, f, _ := newAgent(t)
	install := func() error {
		_, err := a.installCockpit(httptest.NewRequest("POST", "/v1/cockpit/install", nil))
		return err
	}
	if err := install(); err != nil {
		t.Fatal(err)
	}
	want := []string{"apt-get update", "apt-get install -y --no-install-recommends cockpit cockpit-packagekit cockpit-storaged", "systemctl enable --now cockpit.socket"}
	if len(f.calls) != 3 || f.calls[0] != want[0] || f.calls[1] != want[1] || f.calls[2] != want[2] {
		t.Fatalf("%q", f.calls)
	}
	// Installed already: only the socket is made sure of.
	f.calls, f.has["cockpit-bridge"] = nil, true
	if err := install(); err != nil || len(f.calls) != 1 || f.calls[0] != want[2] {
		t.Fatalf("%v %q", err, f.calls)
	}
	f.has["cockpit-bridge"], f.has["apt-get"] = false, false
	if hostadmin.AsError(install()).Code != "noApt" {
		t.Fatal("no apt")
	}
	f.has["apt-get"] = true
	f.fail["apt-get update"] = "E: Could not get lock /var/lib/apt/lists/lock"
	if e := hostadmin.AsError(install()); e == nil || e.Code != "installFailed" {
		t.Fatalf("%v", e)
	}
}
