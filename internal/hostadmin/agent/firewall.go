package agent

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"owohost/internal/firewall"
	"owohost/internal/hostadmin"
	"owohost/internal/peer"
)

// TrialPeriod is how long a firewall change has to be confirmed from the panel before it is undone.
const TrialPeriod = 90 * time.Second

func (a *Agent) trialPeriod() time.Duration {
	if a.Trial > 0 {
		return a.Trial
	}
	return TrialPeriod
}

// fwBackend changes one system's firewall. apply replaces everything the panel manages at once;
// persist makes the confirmed rules survive a restart.
type fwBackend interface {
	name() string
	apply(ctx context.Context, a *Agent, p firewall.Policy, keep []firewall.Protected) error
	persist(ctx context.Context, a *Agent, p firewall.Policy, keep []firewall.Protected) error
	status(ctx context.Context, a *Agent) fwStatus
}

type fwStatus struct {
	Available     bool     `json:"available"`
	Others        []string `json:"others"`        // other firewall managers that are running
	SystemDefault string   `json:"systemDefault"` // Windows: the default inbound action before the panel set one
}

// fwTrial is a change on probation. It is kept on disk too, so a restarted helper undoes it.
type fwTrial struct {
	Previous firewall.Policy `json:"previous"`
	Next     firewall.Policy `json:"next"`
	Deadline time.Time       `json:"deadline"`
	timer    *time.Timer
}

const (
	fwFile    = "firewall.json"
	trialFile = "firewall-trial.json"
	portsFile = "panel-ports.json"
)

// panelPorts are the ports the panel listens on: the ones it last told the helper about, or the
// port in the helper's unit before it ever did.
func (a *Agent) panelPorts() []int {
	var ports []int
	if a.loadJSON(portsFile, &ports) == nil && len(ports) > 0 {
		return ports
	}
	if a.PanelPort > 0 {
		return []int{a.PanelPort}
	}
	return nil
}

// setPanelPorts keeps the panel's ports open while its port changes: both the old and the new one
// during the trial, then the one it keeps. Rules already in force are written again with them.
func (a *Agent) setPanelPorts(r *http.Request) (any, error) {
	var body struct {
		Ports []int `json:"ports"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if len(body.Ports) == 0 || len(body.Ports) > 2 || slices.ContainsFunc(body.Ports, func(p int) bool { return p < 1 || p > 65535 }) {
		return nil, hostadmin.Fail(http.StatusBadRequest, "ports")
	}
	if err := a.saveJSON(portsFile, body.Ports); err != nil {
		return nil, err
	}
	return map[string]any{"ports": body.Ports}, a.refreshFirewall(r.Context())
}

// refreshFirewall writes the rules in force again after something that must stay reachable changed:
// the panel's ports, a WireGuard interface or the internal DNS.
func (a *Agent) refreshFirewall(ctx context.Context) error {
	_, err := os.Stat(filepath.Join(a.Paths.State, fwFile))
	saved := err == nil
	if !saved && a.trial == nil {
		return nil // the panel has not set any rules: nothing is closed
	}
	keep := a.protected(ctx)
	if saved {
		policy, err := a.confirmed(ctx)
		if err != nil {
			return err
		}
		if a.trial == nil {
			if err := a.firewall.apply(ctx, a, policy, keep); err != nil {
				return err
			}
		}
		if err := a.firewall.persist(ctx, a, policy, keep); err != nil {
			return err
		}
	}
	if a.trial != nil {
		return a.firewall.apply(ctx, a, a.trial.Next, keep)
	}
	return nil
}

// confirmed is the last confirmed policy; before the first one, nothing is changed: everything is
// accepted on Linux and Windows keeps its own default.
func (a *Agent) confirmed(ctx context.Context) (firewall.Policy, error) {
	p := firewall.Policy{DefaultInbound: firewall.Accept, Rules: []firewall.Rule{}}
	if s := a.firewall.status(ctx, a); s.SystemDefault == firewall.Drop {
		p.DefaultInbound = firewall.Drop
	}
	return p, a.loadJSON(fwFile, &p)
}

// protected lists what stays open while the default is drop.
func (a *Agent) protected(ctx context.Context) []firewall.Protected {
	keep := []firewall.Protected{{Label: "ICMP", Protocol: "icmp"}}
	for _, port := range a.panelPorts() {
		keep = append(keep, firewall.Protected{Label: "OwO! Host panel", Protocol: firewall.TCP, Port: port})
	}
	// Other panels announce themselves here while pairing; without it only manual adding works.
	keep = append(keep, firewall.Protected{Label: "OwO! Host node discovery", Protocol: firewall.UDP, Port: peer.DiscoveryPort})
	if runtime.GOOS == "windows" {
		return append(keep, firewall.Protected{Label: "Remote Desktop", Protocol: firewall.TCP, Port: 3389})
	}
	ports := map[int]bool{}
	if a.Run.Has("sshd") {
		out, _ := a.Run.Run(ctx, "", "sshd", "-T")
		for _, line := range strings.Split(out, "\n") {
			if f := strings.Fields(line); len(f) == 2 && f[0] == "port" {
				if p, err := strconv.Atoi(f[1]); err == nil {
					ports[p] = true
				}
			}
		}
	}
	if len(ports) == 0 {
		ports[22] = true
	}
	for p := range ports {
		keep = append(keep, firewall.Protected{Label: "SSH", Protocol: firewall.TCP, Port: p})
	}
	if managed, err := a.managed(); err == nil {
		for _, i := range managed {
			keep = append(keep, firewall.Protected{Label: "WireGuard " + i.Name, Protocol: firewall.UDP, Port: i.ListenPort})
		}
	}
	keep = append(keep, a.dnsProtected()...)
	return append(keep, firewall.Protected{Label: "DHCP", Protocol: firewall.UDP, Port: 68}, firewall.Protected{Label: "DHCPv6", Protocol: firewall.UDP, Port: 546})
}

func (a *Agent) firewallView(r *http.Request) (any, error) {
	ctx := r.Context()
	policy, err := a.confirmed(ctx)
	if err != nil {
		return nil, err
	}
	view := map[string]any{
		"backend": a.firewall.name(), "status": a.firewall.status(ctx, a), "policy": policy,
		"protected": a.protected(ctx), "trial": nil, "trialSeconds": int(a.trialPeriod() / time.Second),
	}
	a.mu.Lock()
	if t := a.trial; t != nil {
		view["trial"] = map[string]any{"policy": t.Next, "seconds": max(0, int(time.Until(t.Deadline)/time.Second))}
	}
	a.mu.Unlock()
	return view, nil
}

// changeFirewall applies new rules on trial. Deny rules that close the panel or SSH to everyone are
// refused unless the request says the administrator saw that.
func (a *Agent) changeFirewall(r *http.Request) (any, error) {
	var body struct {
		DefaultInbound string
		Rules          []firewall.Rule
		AcceptRisk     bool
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if a.trial != nil {
		return nil, hostadmin.Fail(http.StatusConflict, "trialPending")
	}
	next := firewall.Policy{DefaultInbound: body.DefaultInbound, Rules: body.Rules}
	if next.Rules == nil {
		next.Rules = []firewall.Rule{}
	}
	for n := range next.Rules {
		if next.Rules[n].ID == "" {
			next.Rules[n].ID = rand.Text()[:12]
		}
	}
	if err := next.Check(); err != nil {
		return nil, err
	}
	ctx := r.Context()
	keep := a.protected(ctx)
	if risky := next.Risky(keep); len(risky) > 0 && !body.AcceptRisk {
		return nil, &hostadmin.Error{Status: http.StatusConflict, Code: "risky", Detail: strings.Join(risky, ", ")}
	}
	if !a.firewall.status(ctx, a).Available {
		return nil, hostadmin.Fail(http.StatusConflict, "firewallUnavailable")
	}
	previous, err := a.confirmed(ctx)
	if err != nil {
		return nil, err
	}
	t := &fwTrial{Previous: previous, Next: next, Deadline: a.Now().Add(a.trialPeriod())}
	// Written before the change, so that a helper that dies halfway still undoes it.
	if err := a.saveJSON(trialFile, t); err != nil {
		return nil, err
	}
	if err := a.firewall.apply(ctx, a, next, keep); err != nil {
		a.firewall.apply(context.WithoutCancel(ctx), a, previous, keep)
		os.Remove(filepath.Join(a.Paths.State, trialFile))
		return nil, err
	}
	a.startTrial(t)
	return map[string]any{"seconds": int(a.trialPeriod() / time.Second)}, nil
}

func (a *Agent) startTrial(t *fwTrial) {
	a.trial = t
	t.timer = time.AfterFunc(t.Deadline.Sub(a.Now()), func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.trial != t {
			return // confirmed or taken back meanwhile
		}
		slog.Warn("the firewall change was not confirmed in time; going back")
		if err := a.endTrial(context.Background()); err != nil {
			slog.Error("take back the firewall change", "error", err)
		}
	})
}

// endTrial goes back to the previous rules. The caller holds the lock.
func (a *Agent) endTrial(ctx context.Context) error {
	t := a.trial
	if t == nil {
		return hostadmin.Fail(http.StatusConflict, "noTrial")
	}
	t.timer.Stop()
	a.trial = nil
	if err := a.firewall.apply(ctx, a, t.Previous, a.protected(ctx)); err != nil {
		return err
	}
	return removeFile(filepath.Join(a.Paths.State, trialFile))
}

func (a *Agent) revertFirewall(r *http.Request) (any, error) {
	return map[string]string{"result": "reverted"}, a.endTrial(r.Context())
}

// confirmFirewall keeps the change. The request reached the helper through the panel after the
// change, which shows the panel can still be reached.
func (a *Agent) confirmFirewall(r *http.Request) (any, error) {
	t := a.trial
	if t == nil {
		return nil, hostadmin.Fail(http.StatusConflict, "noTrial")
	}
	ctx := r.Context()
	if err := a.firewall.persist(ctx, a, t.Next, a.protected(ctx)); err != nil {
		return nil, err
	}
	if err := a.saveJSON(fwFile, t.Next); err != nil {
		return nil, err
	}
	t.timer.Stop()
	a.trial = nil
	return map[string]string{"result": "ok"}, removeFile(filepath.Join(a.Paths.State, trialFile))
}

// RecoverFirewall undoes a change that was on trial when the helper stopped.
func (a *Agent) RecoverFirewall(ctx context.Context) {
	var t fwTrial
	if err := a.loadJSON(trialFile, &t); err != nil || t.Deadline.IsZero() {
		return
	}
	slog.Warn("a firewall change was still on trial when the helper stopped; going back")
	if err := a.firewall.apply(ctx, a, t.Previous, a.protected(ctx)); err != nil {
		slog.Error("take back the firewall change", "error", err)
		return
	}
	removeFile(filepath.Join(a.Paths.State, trialFile))
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// nftables keeps the panel's rules in its own table, so other rules on the host stay untouched.
type nftables struct{}

func (nftables) name() string { return "nftables" }

func (nftables) status(ctx context.Context, a *Agent) fwStatus {
	s := fwStatus{Available: a.Run.Has("nft"), Others: []string{}, SystemDefault: firewall.Accept}
	for _, unit := range []string{"ufw", "firewalld"} {
		if a.systemctl(ctx, "is-active", unit) == "active" {
			s.Others = append(s.Others, unit)
		}
	}
	return s
}

func (nftables) apply(ctx context.Context, a *Agent, p firewall.Policy, keep []firewall.Protected) error {
	file := filepath.Join(a.Paths.State, ".firewall-apply.nft")
	if err := writeFile(file, []byte(p.Nftables(keep)), 0o600); err != nil {
		return err
	}
	defer os.Remove(file)
	_, err := a.run(ctx, 30*time.Second, "", "firewallFailed", "nft", "-f", file)
	return err
}

func (nftables) persist(ctx context.Context, a *Agent, p firewall.Policy, keep []firewall.Protected) error {
	file := filepath.Join(a.Paths.State, "firewall.nft")
	if err := writeFile(file, []byte(p.Nftables(keep)), 0o600); err != nil {
		return err
	}
	unitText := fmt.Sprintf(`[Unit]
Description=OwO! Host firewall (nftables table inet %[1]s)
DefaultDependencies=no
Wants=network-pre.target
Before=network-pre.target
After=local-fs.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f %[2]s
ExecStop=/usr/sbin/nft delete table inet %[1]s

[Install]
WantedBy=multi-user.target
`, firewall.Table, file)
	if err := writeFile(a.Paths.FwUnit, []byte(unitText), 0o644); err != nil {
		return err
	}
	a.systemctl(ctx, "daemon-reload")
	_, err := a.run(ctx, time.Minute, "", "firewallFailed", "systemctl", "enable", "owohost-firewall.service")
	return err
}

// windowsFirewall keeps the panel's rules in one group of Windows Firewall, which saves them itself.
type windowsFirewall struct{}

func (windowsFirewall) name() string { return "windows" }

func (windowsFirewall) powershell(ctx context.Context, a *Agent, script string) (string, error) {
	return a.run(ctx, time.Minute, script, "firewallFailed", "powershell", "-NoProfile", "-NonInteractive", "-Command", "-")
}

func (w windowsFirewall) status(ctx context.Context, a *Agent) fwStatus {
	s := fwStatus{Others: []string{}, SystemDefault: firewall.Accept}
	out, err := w.powershell(ctx, a, "Get-NetFirewallProfile | ForEach-Object { $_.DefaultInboundAction.ToString() } | ConvertTo-Json -Compress\n")
	if err != nil {
		return s
	}
	var actions []string
	if json.Unmarshal([]byte(strings.TrimSpace(out)), &actions) != nil {
		var one string
		json.Unmarshal([]byte(strings.TrimSpace(out)), &one)
		actions = []string{one}
	}
	s.Available = true
	for _, v := range actions {
		// NotConfigured means Windows' own default, which blocks inbound connections.
		if v == "Block" || v == "NotConfigured" {
			s.SystemDefault = firewall.Drop
		}
	}
	return s
}

func (w windowsFirewall) apply(ctx context.Context, a *Agent, p firewall.Policy, keep []firewall.Protected) error {
	_, err := w.powershell(ctx, a, p.PowerShell(keep))
	return err
}

func (windowsFirewall) persist(context.Context, *Agent, firewall.Policy, []firewall.Protected) error {
	return nil
}
