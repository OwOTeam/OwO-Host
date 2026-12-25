package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func firewallAgent(t *testing.T) (*Agent, *fake, Paths) {
	a, f, p := newAgent(t)
	p.FwUnit = filepath.Join(t.TempDir(), "owohost-firewall.service")
	a.Paths, a.PanelPort, a.firewall = p, 8780, nftables{}
	f.has["nft"] = true
	f.answers["sshd -T"] = "port 2045\npasswordauthentication yes\n"
	return a, f, p
}

// nftLoads counts the loads so far. The timer that takes a change back runs on its own goroutine
// while holding the firewall's lock, so the count is read under it.
func nftLoads(a *Agent, f *fake) int {
	a.fwMu.Lock()
	defer a.fwMu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, "nft -f ") {
			n++
		}
	}
	return n
}

const dropWithWeb = `{"defaultInbound":"drop","rules":[{"action":"allow","protocol":"tcp","ports":"443","enabled":true}]}`

func TestAFirewallChangeIsOnTrialUntilConfirmed(t *testing.T) {
	a, f, p := firewallAgent(t)
	code, answer := call(t, a, "PUT", "/v1/firewall", dropWithWeb)
	if code != 200 || answer["seconds"] != float64(90) || nftLoads(a, f) != 1 {
		t.Fatalf("%d %v %v", code, answer, f.calls)
	}
	if _, answer := call(t, a, "PUT", "/v1/firewall", dropWithWeb); answer["error"] != "trialPending" {
		t.Fatalf("one change at a time: %v", answer)
	}
	_, view := call(t, a, "GET", "/v1/firewall", "")
	if view["trial"] == nil || view["policy"].(map[string]any)["defaultInbound"] != "accept" {
		t.Fatalf("the confirmed policy stays the old one until confirmation: %v", view)
	}
	kept := ""
	for _, k := range view["protected"].([]any) {
		kept += k.(map[string]any)["label"].(string) + " "
	}
	if !strings.Contains(kept, "SSH") || !strings.Contains(kept, "OwO! Host panel") {
		t.Fatalf("%s", kept)
	}
	if _, err := os.Stat(p.FwUnit); err == nil {
		t.Fatal("nothing survives a reboot before confirmation")
	}

	if code, _ := call(t, a, "POST", "/v1/firewall/confirm", ""); code != 200 {
		t.Fatal(code)
	}
	saved, _ := os.ReadFile(filepath.Join(p.State, "firewall.nft"))
	for _, want := range []string{"tcp dport 2045 accept", "tcp dport 8780 accept", "tcp dport { 443 } counter accept", "counter drop"} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("missing %q:\n%s", want, saved)
		}
	}
	if unit, _ := os.ReadFile(p.FwUnit); !strings.Contains(string(unit), "nft -f "+filepath.Join(p.State, "firewall.nft")) || !f.ran("systemctl enable owohost-firewall.service") {
		t.Fatalf("%s %v", unit, f.calls)
	}
	if _, answer := call(t, a, "POST", "/v1/firewall/confirm", ""); answer["error"] != "noTrial" {
		t.Fatal(answer)
	}
	_, view = call(t, a, "GET", "/v1/firewall", "")
	if view["trial"] != nil || view["policy"].(map[string]any)["defaultInbound"] != "drop" {
		t.Fatalf("%v", view)
	}
}

func TestAnUnconfirmedChangeIsTakenBack(t *testing.T) {
	a, f, p := firewallAgent(t)
	a.Trial = 50 * time.Millisecond
	call(t, a, "PUT", "/v1/firewall", dropWithWeb)
	deadline := time.Now().Add(2 * time.Second)
	for nftLoads(a, f) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if nftLoads(a, f) != 2 {
		t.Fatalf("the old rules come back: %v", f.calls)
	}
	if _, err := os.Stat(filepath.Join(p.State, trialFile)); err == nil {
		t.Fatal("the trial is over")
	}
	a.fwMu.Lock()
	over := a.trial == nil
	a.fwMu.Unlock()
	if !over {
		t.Fatal("trial still set")
	}

	// Taken back by hand.
	a.Trial = time.Hour
	call(t, a, "PUT", "/v1/firewall", dropWithWeb)
	if code, _ := call(t, a, "POST", "/v1/firewall/revert", ""); code != 200 || nftLoads(a, f) != 4 {
		t.Fatalf("%d %v", code, f.calls)
	}

	// A helper that stopped during a trial undoes it when it starts again.
	call(t, a, "PUT", "/v1/firewall", dropWithWeb)
	b, g, _ := firewallAgent(t)
	b.Paths = p
	b.RecoverFirewall(context.Background())
	if nftLoads(b, g) != 1 {
		t.Fatalf("%v", g.calls)
	}
	if _, err := os.Stat(filepath.Join(p.State, trialFile)); err == nil {
		t.Fatal("recovered")
	}
}

func TestRiskyDenyRulesNeedConsent(t *testing.T) {
	a, f, _ := firewallAgent(t)
	body := `{"defaultInbound":"accept","rules":[{"action":"deny","protocol":"tcp","ports":"2000-3000","enabled":true}]}`
	code, answer := call(t, a, "PUT", "/v1/firewall", body)
	if code != 409 || answer["error"] != "risky" || answer["detail"] != "SSH" || nftLoads(a, f) != 0 {
		t.Fatalf("%d %v", code, answer)
	}
	if code, _ := call(t, a, "PUT", "/v1/firewall", strings.Replace(body, `"rules"`, `"acceptRisk":true,"rules"`, 1)); code != 200 {
		t.Fatal(code)
	}
	a.fwMu.Lock()
	a.trial.timer.Stop()
	a.fwMu.Unlock()
}

func TestFirewallRefusesBadRulesAndFailedLoads(t *testing.T) {
	a, f, p := firewallAgent(t)
	if _, answer := call(t, a, "PUT", "/v1/firewall", `{"defaultInbound":"accept","rules":[{"action":"allow","protocol":"tcp","ports":"99999","enabled":true}]}`); answer["error"] != "ports" {
		t.Fatal(answer)
	}
	f.fail["nft -f "+filepath.Join(p.State, ".firewall-apply.nft")] = "Error: syntax error"
	if code, answer := call(t, a, "PUT", "/v1/firewall", dropWithWeb); code != 502 || answer["error"] != "firewallFailed" {
		t.Fatalf("%d %v", code, answer)
	}
	if _, err := os.Stat(filepath.Join(p.State, trialFile)); err == nil {
		t.Fatal("a failed change leaves no trial")
	}
	f.has["nft"] = false
	if _, answer := call(t, a, "PUT", "/v1/firewall", dropWithWeb); answer["error"] != "firewallUnavailable" {
		t.Fatal(answer)
	}
}

func TestThePanelsPortsStayOpenWhileItMoves(t *testing.T) {
	a, f, _ := firewallAgent(t)
	ports := func() []float64 {
		_, view := call(t, a, "GET", "/v1/firewall", "")
		var out []float64
		for _, k := range view["protected"].([]any) {
			if k.(map[string]any)["label"] == "OwO! Host panel" {
				out = append(out, k.(map[string]any)["port"].(float64))
			}
		}
		return out
	}
	// Before the panel set any rules, the new ports are only remembered.
	if code, _ := call(t, a, "PUT", "/v1/firewall/panel-ports", `{"ports":[8780,9443]}`); code != 200 || nftLoads(a, f) != 0 {
		t.Fatalf("%d %v", code, f.calls)
	}
	if got := ports(); len(got) != 2 || got[1] != 9443 {
		t.Fatalf("%v", got)
	}
	// With rules in force they are loaded again, now with the kept port alone.
	call(t, a, "PUT", "/v1/firewall", dropWithWeb)
	call(t, a, "POST", "/v1/firewall/confirm", "")
	loads := nftLoads(a, f)
	if code, _ := call(t, a, "PUT", "/v1/firewall/panel-ports", `{"ports":[9443]}`); code != 200 || nftLoads(a, f) != loads+1 {
		t.Fatalf("%d %v", code, f.calls)
	}
	if got := ports(); len(got) != 1 || got[0] != 9443 {
		t.Fatalf("%v", got)
	}
	for _, bad := range []string{`{"ports":[]}`, `{"ports":[0]}`, `{"ports":[1,2,3]}`} {
		if _, answer := call(t, a, "PUT", "/v1/firewall/panel-ports", bad); answer["error"] != "ports" {
			t.Errorf("%s: %v", bad, answer)
		}
	}
}

func TestFirewallIsNotSavedOverAnothersChange(t *testing.T) {
	a, f, _ := firewallAgent(t)
	_, seen := call(t, a, "GET", "/v1/firewall", "")
	stale := strings.Replace(dropWithWeb, "{", fmt.Sprintf(`{"revision":%q,`, seen["revision"]), 1)
	other := `{"defaultInbound":"accept","rules":[{"action":"allow","protocol":"tcp","ports":"8443","enabled":true}]}`
	if code, answer := call(t, a, "PUT", "/v1/firewall", other); code != 200 {
		t.Fatal(code, answer)
	}
	if code, answer := call(t, a, "POST", "/v1/firewall/confirm", ""); code != 200 {
		t.Fatal(code, answer)
	}
	loads := nftLoads(a, f)
	if code, answer := call(t, a, "PUT", "/v1/firewall", stale); code != 409 || answer["error"] != "changed" || nftLoads(a, f) != loads {
		t.Fatal(code, answer)
	}
	_, seen = call(t, a, "GET", "/v1/firewall", "")
	if code, answer := call(t, a, "PUT", "/v1/firewall", strings.Replace(dropWithWeb, "{", fmt.Sprintf(`{"revision":%q,`, seen["revision"]), 1)); code != 200 {
		t.Fatal(code, answer)
	}
	a.fwMu.Lock()
	a.trial.timer.Stop()
	a.fwMu.Unlock()
}
