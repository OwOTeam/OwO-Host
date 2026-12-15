package agent

import (
	"context"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"time"

	"owohost/internal/firewall"
)

// MigrateOldNames moves what the helper set up before the rename to OwO! Host: the firewall table
// or rule group, the sshd drop-in and the SSH CA files. It runs when the helper starts and does
// nothing once the old ones are gone. Each step keeps the old setup working until the new one is
// in place, so a failure leaves the host as it was and is tried again at the next start.
// Remove this after the release that follows the rename.
func (a *Agent) MigrateOldNames(ctx context.Context) {
	if runtime.GOOS == "windows" {
		a.migrateRuleGroup(ctx)
		return
	}
	a.migrateFirewallTable(ctx)
	a.migrateSSH(ctx)
}

// migrateFirewallTable loads the confirmed rules into the new table, then retires the old unit
// and deletes the old table. Both tables hold the same rules for that moment. The old unit is
// often inactive (it only runs at boot), so stopping it alone would leave the old table loaded.
func (a *Agent) migrateFirewallTable(ctx context.Context) {
	if _, err := os.Stat(a.Paths.Old.FwUnit); err != nil {
		return
	}
	policy, err := a.confirmed(ctx)
	if err != nil {
		slog.Error("move the firewall to the new table", "error", err)
		return
	}
	keep := a.protected(ctx)
	if err := a.firewall.apply(ctx, a, policy, keep); err != nil {
		slog.Error("move the firewall to the new table", "error", err)
		return
	}
	if err := a.firewall.persist(ctx, a, policy, keep); err != nil {
		slog.Error("move the firewall to the new table", "error", err)
		return
	}
	unit := strings.TrimSuffix(lastElem(a.Paths.Old.FwUnit), ".service")
	a.systemctl(ctx, "disable", "--now", unit)
	os.Remove(a.Paths.Old.FwUnit)
	a.systemctl(ctx, "daemon-reload")
	// Gone already when the unit's ExecStop ran; "list" first so a missing table is no error.
	if _, err := a.Run.Run(ctx, "", "nft", "list", "table", "inet", firewall.OldTable); err == nil {
		if _, err := a.run(ctx, 30*time.Second, "", "firewallFailed", "nft", "delete", "table", "inet", firewall.OldTable); err != nil {
			slog.Error("delete the old firewall table", "error", err)
			return
		}
	}
	slog.Info("firewall moved", "from", firewall.OldTable, "to", firewall.Table)
}

// migrateSSH rewrites the drop-in under its new name with the CA files at their new paths. sshd
// must accept it, as for any change; otherwise the old drop-in comes back.
func (a *Agent) migrateSSH(ctx context.Context) {
	old, err := os.ReadFile(a.Paths.Old.DropIn)
	if err != nil {
		return
	}
	if ca, err := os.ReadFile(a.Paths.Old.CAPublic); err == nil {
		if err := writeFile(a.Paths.CAPublic, ca, 0o644); err != nil {
			slog.Error("move the SSH CA", "error", err)
			return
		}
	}
	s, err := a.loadSSH()
	if err != nil {
		slog.Error("move the sshd drop-in", "error", err)
		return
	}
	os.Remove(a.Paths.Old.DropIn)
	if err := a.writeSSHD(ctx, s); err != nil {
		slog.Error("move the sshd drop-in; the old one is kept", "error", err)
		writeFile(a.Paths.Old.DropIn, old, 0o644)
		return
	}
	os.Remove(a.Paths.Old.CAPublic)
	os.Remove(a.Paths.Old.Revoked)
	slog.Info("sshd drop-in moved", "to", a.Paths.DropIn)
}

// migrateRuleGroup rewrites the panel's rules when Windows Firewall still has some in the old
// group; the rewrite removes the old group.
func (a *Agent) migrateRuleGroup(ctx context.Context) {
	w, ok := a.firewall.(windowsFirewall)
	if !ok {
		return
	}
	out, err := w.powershell(ctx, a, "@(Get-NetFirewallRule -Group '"+firewall.OldGroup+"' -ErrorAction SilentlyContinue).Count\n")
	if err != nil || strings.TrimSpace(out) == "0" {
		return
	}
	policy, err := a.confirmed(ctx)
	if err == nil {
		err = a.firewall.apply(ctx, a, policy, a.protected(ctx))
	}
	if err != nil {
		slog.Error("move the firewall rules to the new group", "error", err)
		return
	}
	slog.Info("firewall rules moved", "from", firewall.OldGroup, "to", firewall.Group)
}

func lastElem(path string) string { return path[strings.LastIndexAny(path, `/\`)+1:] }
