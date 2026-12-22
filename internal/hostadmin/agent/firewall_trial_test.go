package agent

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"owohost/internal/firewall"
	"owohost/internal/services"
)

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

// A package install holds the lock for changes for minutes. The rules on trial must be taken back,
// kept and seen meanwhile.
func TestASlowInstallDoesNotDelayTheFirewall(t *testing.T) {
	a, f, _ := firewallAgent(t)
	f.has["smartctl"] = false
	installing, release := make(chan struct{}), make(chan struct{})
	a.Run = &hooked{fake: f, before: func(line string) {
		if strings.HasPrefix(line, "apt-get install") {
			close(installing)
			<-release
		}
	}}
	done := make(chan struct{})
	go func() {
		call(t, a, "POST", "/v1/components/smartmontools/install", "")
		close(done)
	}()
	<-installing

	a.Trial = 50 * time.Millisecond
	if code, answer := call(t, a, "PUT", "/v1/firewall", dropWithWeb); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	eventually(t, "the trial is taken back during the install", func() bool { return nftLoads(a, f) == 2 })
	a.Trial = time.Hour
	call(t, a, "PUT", "/v1/firewall", dropWithWeb)
	if code, answer := call(t, a, "POST", "/v1/firewall/confirm", ""); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	if code, _ := call(t, a, "PUT", "/v1/firewall/panel-ports", `{"ports":[9443]}`); code != 200 {
		t.Fatal(code)
	}
	select {
	case <-done:
		t.Fatal("the install must still be running for this test to mean anything")
	default:
	}
	close(release)
	<-done
}

// A WireGuard interface made or deleted around a trial keeps the right ports open afterwards, and the
// two locks do not block each other.
func TestWireGuardPortsStayRightAroundATrial(t *testing.T) {
	a, f, p := firewallAgent(t)
	loaded := ""
	a.Run = &hooked{fake: f, before: func(line string) {
		if strings.HasPrefix(line, "nft -f ") {
			raw, _ := os.ReadFile(strings.TrimPrefix(line, "nft -f "))
			loaded = string(raw)
		}
	}}
	call(t, a, "PUT", "/v1/firewall", dropWithWeb)
	call(t, a, "POST", "/v1/firewall/confirm", "")
	a.Trial = 5 * time.Millisecond
	for range 10 {
		call(t, a, "PUT", "/v1/firewall", dropWithWeb)
		createWG(t, a, "wg0", "51820")
		call(t, a, "DELETE", "/v1/wireguard/interfaces/wg0", "")
	}
	createWG(t, a, "wg0", "51820")
	over := func() bool { a.fwMu.Lock(); defer a.fwMu.Unlock(); return a.trial == nil }
	eventually(t, "the last trial ends", over)
	a.fwMu.Lock()
	defer a.fwMu.Unlock()
	saved, _ := os.ReadFile(filepath.Join(p.State, "firewall.nft"))
	for _, text := range []string{loaded, string(saved)} {
		if !strings.Contains(text, "udp dport 51820 accept") {
			t.Fatalf("%s", text)
		}
	}
}

func TestAFailedRevertIsTriedAgain(t *testing.T) {
	a, f, p := firewallAgent(t)
	call(t, a, "PUT", "/v1/firewall", dropWithWeb)
	load := "nft -f " + filepath.Join(p.State, ".firewall-apply.nft")
	f.fail[load] = "Error: busy"
	a.Trial = 30 * time.Millisecond // the pause before it is tried again
	if code, answer := call(t, a, "POST", "/v1/firewall/revert", ""); code != 502 || answer["error"] != "firewallFailed" {
		t.Fatalf("%d %v", code, answer)
	}
	_, view := call(t, a, "GET", "/v1/firewall", "")
	if trial, ok := view["trial"].(map[string]any); !ok || trial["seconds"] != float64(0) {
		t.Fatalf("the rules on trial are still in force, and the page must say so: %v", view["trial"])
	}
	loads := nftLoads(a, f)
	eventually(t, "tried again by itself", func() bool { return nftLoads(a, f) > loads })
	if _, err := os.Stat(filepath.Join(p.State, trialFile)); err != nil {
		t.Fatal("a restarted helper has to go on")
	}
	f.mu.Lock()
	delete(f.fail, load)
	f.mu.Unlock()
	eventually(t, "taken back in the end", func() bool {
		_, err := os.Stat(filepath.Join(p.State, trialFile))
		return os.IsNotExist(err)
	})
	if _, view := call(t, a, "GET", "/v1/firewall", ""); view["trial"] != nil {
		t.Fatalf("%v", view["trial"])
	}
}

// What stands in the trial file goes into a script, so it is checked like a request.
func TestATamperedTrialIsNotApplied(t *testing.T) {
	a, f, p := firewallAgent(t)
	call(t, a, "PUT", "/v1/firewall", dropWithWeb)
	call(t, a, "POST", "/v1/firewall/confirm", "")
	loaded := ""
	a.Run = &hooked{fake: f, before: func(line string) {
		if strings.HasPrefix(line, "nft -f ") {
			raw, _ := os.ReadFile(strings.TrimPrefix(line, "nft -f "))
			loaded = string(raw)
		}
	}}
	for _, planted := range []string{
		`{"previous":{"defaultInbound":"accept","rules":[{"id":"x","action":"allow","protocol":"tcp; evil #","enabled":true}]},"next":{},"deadline":"2026-12-15T10:00:00Z"}`,
		`not json`,
	} {
		loaded = ""
		os.WriteFile(filepath.Join(p.State, trialFile), []byte(planted), 0o600)
		a.RecoverFirewall(context.Background())
		if strings.Contains(loaded, "evil") || !strings.Contains(loaded, "tcp dport { 443 }") || !strings.Contains(loaded, "counter drop") {
			t.Fatalf("the confirmed rules come back instead:\n%s", loaded)
		}
		if _, err := os.Stat(filepath.Join(p.State, trialFile)); err == nil {
			t.Fatal("recovered")
		}
	}
	os.WriteFile(filepath.Join(p.State, fwFile), []byte(`{"defaultInbound":"accept","rules":[{"id":"x","action":"allow","protocol":"evil","enabled":true}]}`), 0o600)
	loads := nftLoads(a, f)
	if code, _ := call(t, a, "PUT", "/v1/firewall/panel-ports", `{"ports":[9443]}`); code != 500 || nftLoads(a, f) != loads {
		t.Fatalf("%d: the saved policy is checked too", code)
	}
}

func TestSSHPortsIncludeTheOnesOfListenAddresses(t *testing.T) {
	a, f, _ := firewallAgent(t)
	f.answers["sshd -T"] = "port 22\nlistenaddress [::]:2222\nlistenaddress 0.0.0.0:2022\npasswordauthentication yes\n"
	var ports []int
	for _, k := range a.protected(context.Background()) {
		if k.Label == "SSH" {
			ports = append(ports, k.Port)
		}
	}
	slices.Sort(ports)
	if !slices.Equal(ports, []int{22, 2022, 2222}) {
		t.Fatalf("%v", ports)
	}
}

func TestRulesAnotherProgramRemovedAreReported(t *testing.T) {
	a, f, p := firewallAgent(t)
	missing := func() bool {
		_, view := call(t, a, "GET", "/v1/firewall", "")
		return view["status"].(map[string]any)["missing"].(bool)
	}
	f.fail["nft list table inet owohost"] = "Error: No such file or directory"
	if missing() {
		t.Fatal("no rules were set yet")
	}
	call(t, a, "PUT", "/v1/firewall", dropWithWeb)
	call(t, a, "POST", "/v1/firewall/confirm", "")
	if !missing() {
		t.Fatal("the table is gone")
	}
	delete(f.fail, "nft list table inet owohost")
	if missing() {
		t.Fatal("the table is there")
	}
	if unit, _ := os.ReadFile(p.FwUnit); !strings.Contains(string(unit), "After=local-fs.target nftables.service\n") {
		t.Fatalf("%s", unit)
	}
}

// decoded is the script inside what PowerShell gets.
func decoded(t *testing.T, input string) string {
	t.Helper()
	if strings.Count(input, "\n") != 1 || !strings.HasSuffix(input, "\n") || strings.ContainsFunc(input, func(r rune) bool { return r > 126 }) {
		t.Fatalf("one line of ASCII: %q", input)
	}
	_, rest, _ := strings.Cut(input, "FromBase64String('")
	code, _, _ := strings.Cut(rest, "')")
	raw, err := base64.StdEncoding.DecodeString(code)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

type powershell struct {
	*fake
	t        *testing.T
	profiles string
	scripts  []string
}

func (p *powershell) Run(_ context.Context, input, name string, _ ...string) (string, error) {
	if name != "powershell" {
		return "", nil
	}
	script := decoded(p.t, input)
	p.scripts = append(p.scripts, script)
	if script == profilesScript {
		return p.profiles, nil
	}
	return "", nil
}

func TestWindowsScriptsAreASCIIAndProfilesThatAreOffAreNamed(t *testing.T) {
	a, f, _ := firewallAgent(t)
	shell := &powershell{fake: f, t: t, profiles: `[{"name":"Domain","action":"Allow","enabled":"True"},{"name":"Public","action":"NotConfigured","enabled":"False"}]` + "\r\n"}
	a.Run, a.firewall = shell, windowsFirewall{}
	s := a.firewall.status(context.Background(), a)
	if !s.Available || !slices.Equal(s.Off, []string{"Public"}) || s.SystemDefault != firewall.Drop {
		t.Fatalf("%+v", s)
	}
	body := strings.Replace(dropWithWeb, `"ports"`, `"comment":"远程桌面呢","ports"`, 1)
	if code, answer := call(t, a, "PUT", "/v1/firewall", body); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	if last := shell.scripts[len(shell.scripts)-1]; !strings.Contains(last, "'OwO! Host: 远程桌面呢'") {
		t.Fatalf("%s", last)
	}
	call(t, a, "POST", "/v1/firewall/revert", "")
	shell.profiles = "garbage"
	if a.firewall.status(context.Background(), a).Available {
		t.Fatal("a state that cannot be read is not a working firewall")
	}
}

func TestWindowsServiceNamesIgnoreCase(t *testing.T) {
	a, _, p := newAgent(t)
	for windows, want := range map[bool]bool{true: true, false: runtime.GOOS == "windows"} {
		a.windows = windows
		if a.sameService("spooler", "Spooler") != want || a.sameService("spooler", "spoolers") {
			t.Errorf("windows %v", windows)
		}
	}
	os.MkdirAll(p.State, 0o700)
	os.WriteFile(filepath.Join(p.State, "services.json"), []byte(`["spooler"]`), 0o600)
	a.windows, a.services = true, oneService{}
	_, list := call(t, a, "GET", "/v1/services", "")
	got := list["services"].([]any)
	if len(got) != 1 || got[0].(map[string]any)["name"] != "Spooler" || got[0].(map[string]any)["allowed"] != true {
		t.Fatalf("one row with the real name: %v", got)
	}
	if code, answer := call(t, a, "POST", "/v1/services/Spooler", `{"action":"restart"}`); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
}

// oneService is a service manager with one running service.
type oneService struct{}

func (oneService) list(context.Context, *Agent) ([]services.Service, error) {
	return []services.Service{{Name: "Spooler", State: "running"}}, nil
}
func (oneService) act(context.Context, *Agent, string, string) error { return nil }
func (oneService) logs(context.Context, *Agent, string) (string, error) {
	return "", nil
}
