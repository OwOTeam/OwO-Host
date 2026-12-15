package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func oldSetup(t *testing.T) (*Agent, *fake, Paths) {
	t.Helper()
	a, f, p := newAgent(t)
	dir := filepath.Dir(p.Passwd)
	a.Paths.FwUnit = filepath.Join(dir, "owohost-firewall.service")
	a.Paths.Old = OldPaths{
		FwUnit: filepath.Join(dir, "owovm-firewall.service"), DropIn: filepath.Join(dir, "sshd_config.d", "10-owovm.conf"),
		CAPublic: filepath.Join(dir, "owovm_ca.pub"), Revoked: filepath.Join(dir, "owovm_revoked"),
	}
	os.MkdirAll(p.State, 0o700)
	os.MkdirAll(filepath.Dir(a.Paths.Old.DropIn), 0o755)
	return a, f, a.Paths
}

func TestMigrateMovesTheFirewallTableBeforeDroppingTheOldOne(t *testing.T) {
	a, f, p := oldSetup(t)
	os.WriteFile(p.Old.FwUnit, []byte("[Service]\n"), 0o644)
	os.WriteFile(filepath.Join(p.State, fwFile), []byte(`{"defaultInbound":"drop","rules":[]}`), 0o600)
	a.MigrateOldNames(t.Context())
	load, enable, drop := -1, -1, -1
	for i, c := range f.calls {
		switch {
		case strings.HasPrefix(c, "nft -f"):
			load = i
		case c == "systemctl enable owohost-firewall.service":
			enable = i
		case c == "systemctl disable --now owovm-firewall":
			drop = i
		}
	}
	if load < 0 || enable < load || drop < enable {
		t.Fatalf("order: %v", f.calls)
	}
	// The old unit was not running, so its ExecStop never deleted the table: the helper does.
	if i := slices.Index(f.calls, "nft delete table inet owovm"); i < drop {
		t.Fatalf("old table not deleted after the switch: %v", f.calls)
	}
	if _, err := os.Stat(p.Old.FwUnit); err == nil {
		t.Fatal("old unit still there")
	}
	unit, _ := os.ReadFile(p.FwUnit)
	if !strings.Contains(string(unit), "table inet owohost") {
		t.Fatalf("new unit: %s", unit)
	}
}

func TestMigrateKeepsTheOldFirewallWhenTheNewTableFails(t *testing.T) {
	a, f, p := oldSetup(t)
	os.WriteFile(p.Old.FwUnit, []byte("[Service]\n"), 0o644)
	f.fail["nft -f "+filepath.Join(p.State, ".firewall-apply.nft")] = "syntax error"
	a.MigrateOldNames(t.Context())
	if f.ran("systemctl disable --now owovm-firewall") {
		t.Fatal("old table dropped although the new one did not load")
	}
	if _, err := os.Stat(p.Old.FwUnit); err != nil {
		t.Fatal("old unit removed")
	}
}

func TestMigrateMovesTheSSHDropInAndCA(t *testing.T) {
	a, _, p := oldSetup(t)
	os.WriteFile(p.Old.DropIn, []byte("TrustedUserCAKeys "+p.Old.CAPublic+"\n"), 0o644)
	os.WriteFile(p.Old.CAPublic, []byte("ssh-ed25519 AAAA owovm-user-ca\n"), 0o644)
	os.WriteFile(p.Old.Revoked, nil, 0o644)
	a.MigrateOldNames(t.Context())
	drop, err := os.ReadFile(p.DropIn)
	if err != nil || !strings.Contains(string(drop), "TrustedUserCAKeys "+p.CAPublic) {
		t.Fatalf("new drop-in: %s %v", drop, err)
	}
	if ca, _ := os.ReadFile(p.CAPublic); !strings.Contains(string(ca), "owovm-user-ca") {
		t.Fatalf("CA not carried over: %s", ca)
	}
	for _, old := range []string{p.Old.DropIn, p.Old.CAPublic, p.Old.Revoked} {
		if _, err := os.Stat(old); err == nil {
			t.Fatalf("%s left behind", old)
		}
	}
}

func TestMigrateRestoresTheOldDropInWhenSSHDRefuses(t *testing.T) {
	a, f, p := oldSetup(t)
	os.WriteFile(p.Old.DropIn, []byte("old\n"), 0o644)
	f.fail["sshd -t"] = "bad"
	a.MigrateOldNames(t.Context())
	if got, _ := os.ReadFile(p.Old.DropIn); string(got) != "old\n" {
		t.Fatalf("old drop-in: %q", got)
	}
	if _, err := os.Stat(p.DropIn); err == nil {
		t.Fatal("new drop-in kept although sshd refused it")
	}
}

func TestMigrateDoesNothingOnANewInstall(t *testing.T) {
	a, f, _ := oldSetup(t)
	a.MigrateOldNames(t.Context())
	if len(f.calls) != 0 {
		t.Fatal(f.calls)
	}
}
