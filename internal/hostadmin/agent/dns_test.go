package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"owohost/internal/firewall"
	"owohost/internal/hostadmin"
)

const dnsOn = `{"enabled":true,"interfaces":[{"name":"wg0","clientDns":true}],"suffix":"home.arpa","upstreams":["192.168.0.1"]}`

// newDNSAgent has one interface, wg0, and a DNS server that answers from the configuration in force.
func newDNSAgent(t *testing.T) (*Agent, *fake, Paths) {
	t.Helper()
	a, f, _ := newAgent(t)
	a.Paths.DNSUnit = filepath.Join(t.TempDir(), dnsUnit)
	a.Paths.FwUnit = filepath.Join(t.TempDir(), "owohost-firewall.service")
	a.dnsWait = 0
	f.has["dnsmasq"], f.has["nft"] = true, true
	f.answers["systemctl is-active "+dnsUnit] = "active\n"
	f.answers["systemctl is-active wg-quick@wg0"] = "active\n"
	a.ask = func(_ context.Context, server netip.Addr, name string, kind uint16) (dnsAnswer, error) {
		if server.String() == "192.168.0.1" {
			return dnsAnswer{Addrs: []netip.Addr{netip.MustParseAddr("93.184.215.14")}}, nil
		}
		conf, err := os.ReadFile(a.dnsConf())
		if err != nil {
			return dnsAnswer{}, errors.New("connection refused")
		}
		for _, line := range strings.Split(string(conf), "\n") {
			if rest, ok := strings.CutPrefix(line, "host-record="+name+","); ok && kind == typeA {
				return dnsAnswer{Addrs: []netip.Addr{netip.MustParseAddr(rest)}}, nil
			}
		}
		return dnsAnswer{Code: dnsNotFound}, nil
	}
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces", `{"name":"wg0","address":"10.8.0.1/24","listenPort":51820,"endpoint":"vpn.example.com","dns":["192.168.0.1"],"routes":[]}`); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	f.calls = nil
	return a, f, a.Paths
}

func TestDNSIsCheckedStartedAskedAndTurnedOff(t *testing.T) {
	a, f, p := newDNSAgent(t)
	_, view := call(t, a, "GET", "/v1/dns", "")
	if view["enabled"] != false || view["suffix"] != "home.arpa" || view["upstreams"].([]any)[0] != "192.168.0.1" || view["health"] != nil {
		t.Fatalf("before the first set-up the clients' server is suggested: %v", view)
	}
	if code, answer := call(t, a, "PUT", "/v1/dns", dnsOn); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	order := strings.Join(f.calls, "\n")
	if test, restart := strings.Index(order, "dnsmasq --test --conf-file="+a.dnsConf()+".new"), strings.Index(order, "systemctl restart "+dnsUnit); test < 0 || restart < test {
		t.Fatalf("checked before the restart: %s", order)
	}
	if unit, _ := os.ReadFile(p.DNSUnit); !strings.Contains(string(unit), "--conf-file="+a.dnsConf()) {
		t.Fatalf("%s", unit)
	}
	i, err := a.loadInterface("wg0")
	if err != nil || !i.UsesDNS() {
		t.Fatalf("client configurations name the server: %v %v", i.DNS, err)
	}
	if code, answer := call(t, a, "POST", "/v1/dns/records", `{"records":[{"name":"git","address":"192.168.0.21","enabled":true},{"name":"www.example.com","address":"10.8.0.7","enabled":true}]}`); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	_, view = call(t, a, "GET", "/v1/dns", "")
	records := view["records"].([]any)
	git, www := records[0].(map[string]any), records[1].(map[string]any)
	// wg0 is no gateway, so its clients do not get to the LAN.
	if git["name"] != "git.home.arpa" || git["unreachable"] != true || git["public"] != false || www["public"] != true || www["unreachable"] != false {
		t.Fatalf("%v", records)
	}
	if h := view["health"].(map[string]any); view["active"] != true || h["answers"] != true || h["upstream"] != true {
		t.Fatalf("%v", view)
	}
	_, answer := call(t, a, "GET", "/v1/dns/diagnose?name=git", "")
	if l := answer["lookup"].(map[string]any); l["source"] != "record" || l["addresses"].([]any)[0] != "192.168.0.21" {
		t.Fatalf("%v", answer)
	}
	_, answer = call(t, a, "GET", "/v1/dns/diagnose?name=nothing", "")
	if l := answer["lookup"].(map[string]any); l["source"] != "suffix" {
		t.Fatalf("%v", answer)
	}
	_, answer = call(t, a, "GET", "/v1/dns/diagnose", "")
	for _, c := range answer["checks"].([]any) {
		if c.(map[string]any)["ok"] != true {
			t.Errorf("%v", c)
		}
	}
	if code, answer := call(t, a, "DELETE", "/v1/dns/records/git.home.arpa", ""); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}

	// Turning it off needs nothing but that, keeps the records and gives clients their old server.
	if code, answer := call(t, a, "PUT", "/v1/dns", `{"enabled":false}`); code != 200 || !f.ran("systemctl disable --now "+dnsUnit) {
		t.Fatalf("%d %v", code, answer)
	}
	if i, _ := a.loadInterface("wg0"); i.UsesDNS() || i.DNS[0].String() != "192.168.0.1" {
		t.Fatalf("%v", i.DNS)
	}
	if d, _ := a.loadDNS(); d.Enabled || len(d.Records) != 1 {
		t.Fatalf("%+v", d)
	}
}

func TestAFailedDNSChangeKeepsThePreviousOne(t *testing.T) {
	a, f, _ := newDNSAgent(t)
	call(t, a, "PUT", "/v1/dns", dnsOn)
	if code, answer := call(t, a, "POST", "/v1/dns/records", `{"records":[{"name":"git","address":"192.168.0.21","enabled":true}]}`); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	good, _ := os.ReadFile(a.dnsConf())
	add := `{"records":[{"name":"a","address":"192.168.0.30","enabled":true}]}`
	unchanged := func(why string) {
		t.Helper()
		if now, _ := os.ReadFile(a.dnsConf()); string(now) != string(good) {
			t.Fatalf("%s: %s", why, now)
		}
		if d, _ := a.loadDNS(); len(d.Records) != 1 {
			t.Fatalf("%s: %+v", why, d.Records)
		}
	}

	f.fail["dnsmasq --test --conf-file="+a.dnsConf()+".new"] = "dnsmasq: bad option at line 9"
	f.calls = nil
	if code, answer := call(t, a, "POST", "/v1/dns/records", add); code != 502 || answer["error"] != "dnsFailed" || !strings.Contains(answer["detail"].(string), "bad option") {
		t.Fatalf("%d %v", code, answer)
	}
	if f.ran("systemctl restart") {
		t.Fatal("a refused file never reaches the service")
	}
	unchanged("refused by dnsmasq")
	delete(f.fail, "dnsmasq --test --conf-file="+a.dnsConf()+".new")

	// It starts but does not answer: the old file comes back and the service runs with it.
	works := a.ask
	a.ask = func(ctx context.Context, s netip.Addr, name string, kind uint16) (dnsAnswer, error) {
		if conf, _ := os.ReadFile(a.dnsConf()); string(conf) != string(good) {
			return dnsAnswer{}, errors.New("no answer")
		}
		return works(ctx, s, name, kind)
	}
	f.calls = nil
	if code, answer := call(t, a, "POST", "/v1/dns/records", add); code != 502 || answer["error"] != "dnsFailed" {
		t.Fatalf("%d %v", code, answer)
	}
	restarts := 0
	for _, c := range f.calls {
		if c == "systemctl restart "+dnsUnit {
			restarts++
		}
	}
	if restarts != 2 {
		t.Fatalf("restarted with the old file: %v", f.calls)
	}
	unchanged("no answer")
}

func TestAFirstDNSStartThatFailsLeavesNothingBehind(t *testing.T) {
	a, f, _ := newDNSAgent(t)
	a.ask = func(context.Context, netip.Addr, string, uint16) (dnsAnswer, error) {
		return dnsAnswer{}, errors.New("no answer")
	}
	if code, answer := call(t, a, "PUT", "/v1/dns", dnsOn); code != 502 || answer["error"] != "dnsFailed" {
		t.Fatalf("%d %v", code, answer)
	}
	if _, err := os.Stat(a.dnsConf()); err == nil || !f.ran("systemctl disable --now "+dnsUnit) {
		t.Fatal("the service is off again")
	}
	if i, _ := a.loadInterface("wg0"); i.UsesDNS() {
		t.Fatal("clients are not sent to a server that does not run")
	}
}

func TestDNSNeedsPort53ForItself(t *testing.T) {
	a, f, _ := newDNSAgent(t)
	const ss = "ss -Hlntup"
	free := `udp UNCONN 0 0 127.0.0.53%lo:53 0.0.0.0:* users:(("systemd-resolve",pid=700,fd=16))
udp UNCONN 0 0 192.168.122.1:53 0.0.0.0:* users:(("dnsmasq",pid=900,fd=5))
tcp LISTEN 0 4096 0.0.0.0:5353 0.0.0.0:* users:(("other",pid=901,fd=5))
`
	for line, who := range map[string]string{
		`udp UNCONN 0 0 0.0.0.0:53 0.0.0.0:* users:(("named",pid=1,fd=5))`:    "named",
		`tcp LISTEN 0 10 *:53 *:* users:(("pihole-FTL",pid=2,fd=5))`:          "pihole-FTL",
		`tcp LISTEN 0 10 [::]:53 [::]:* users:(("unbound",pid=3,fd=5))`:       "unbound",
		`udp UNCONN 0 0 10.8.0.1:53 0.0.0.0:* users:(("dnsmasq",pid=4,fd=5))`: "dnsmasq",
	} {
		f.answers[ss] = free + line
		if code, answer := call(t, a, "PUT", "/v1/dns", dnsOn); code != 409 || answer["error"] != "dnsPortTaken" || answer["detail"] != who {
			t.Errorf("%s: %d %v", line, code, answer)
		}
	}
	// Its own service holds the port when the settings change.
	f.answers[ss] = free + `udp UNCONN 0 0 10.8.0.1:53 0.0.0.0:* users:(("dnsmasq",pid=44,fd=5))`
	f.answers["systemctl show --property=MainPID --value "+dnsUnit] = "44\n"
	if code, answer := call(t, a, "PUT", "/v1/dns", dnsOn); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
}

func TestDNSRefusesWhatItCannotServe(t *testing.T) {
	a, f, _ := newDNSAgent(t)
	for body, want := range map[string]string{
		`{"enabled":true,"interfaces":[],"suffix":"home.arpa","upstreams":["192.168.0.1"]}`:                    "interface",
		`{"enabled":true,"interfaces":[{"name":"wg9"}],"suffix":"home.arpa","upstreams":["192.168.0.1"]}`:      "interface",
		`{"enabled":true,"interfaces":[{"name":"../wg0"}],"suffix":"home.arpa","upstreams":["192.168.0.1"]}`:   "interface",
		`{"enabled":true,"interfaces":[{"name":"wg0"}],"suffix":"local","upstreams":["192.168.0.1"]}`:          "suffix",
		`{"enabled":true,"interfaces":[{"name":"wg0"}],"suffix":"home.arpa","upstreams":["127.0.0.1"]}`:        "upstream",
		`{"enabled":true,"interfaces":[{"name":"wg0"}],"suffix":"home.arpa","upstreams":["1.1.1.1"],"x":true}`: "invalid",
	} {
		if code, answer := call(t, a, "PUT", "/v1/dns", body); code != 400 || answer["error"] != want {
			t.Errorf("%s: %d %v, want %s", body, code, answer, want)
		}
	}
	f.has["dnsmasq"] = false
	if code, answer := call(t, a, "PUT", "/v1/dns", dnsOn); code != 409 || answer["error"] != "notInstalled" {
		t.Fatalf("%d %v", code, answer)
	}
	if f.ran("systemctl enable") {
		t.Fatalf("%v", f.calls)
	}
}

// Under default deny, DNS opens port 53 on its own interfaces only, and a new WireGuard interface
// gets its port at once; both reach the file loaded at boot.
func TestReservedInletsFollowDNSAndWireGuard(t *testing.T) {
	a, _, p := newDNSAgent(t)
	a.saveJSON(fwFile, firewall.Policy{DefaultInbound: firewall.Drop, Rules: []firewall.Rule{}})
	rules := func() string {
		data, _ := os.ReadFile(filepath.Join(p.State, "firewall.nft"))
		return string(data)
	}
	if code, answer := call(t, a, "PUT", "/v1/dns", dnsOn); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	for _, want := range []string{`iifname "wg0" udp dport 53 accept`, `iifname "wg0" tcp dport 53 accept`} {
		if !strings.Contains(rules(), want) {
			t.Fatalf("missing %s in %s", want, rules())
		}
	}
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces", `{"name":"wg1","address":"10.9.0.1/24","listenPort":51999,"endpoint":"vpn.example.com","dns":[],"routes":[]}`); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	if !strings.Contains(rules(), "udp dport 51999 accept") || strings.Contains(rules(), `iifname "wg1"`) {
		t.Fatalf("%s", rules())
	}
	if code, answer := call(t, a, "PUT", "/v1/wireguard/interfaces/wg1", `{"endpoint":"vpn.example.com","listenPort":51998,"dns":[],"routes":[]}`); code != 200 || strings.Contains(rules(), "51999") || !strings.Contains(rules(), "51998") {
		t.Fatalf("%d %v %s", code, answer, rules())
	}
	// Deleting the last interface DNS answers on turns it off.
	if code, answer := call(t, a, "DELETE", "/v1/wireguard/interfaces/wg0", ""); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	if d, _ := a.loadDNS(); d.Enabled || len(d.Interfaces) != 0 || strings.Contains(rules(), "dport 53 ") {
		t.Fatalf("%+v %s", d, rules())
	}
}

func TestAnotherInterfaceKeepsItsClientDNS(t *testing.T) {
	a, _, _ := newDNSAgent(t)
	// Some other DNS server of the administrator's runs on wg1's own address.
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces", `{"name":"wg1","address":"10.9.0.1/24","listenPort":51999,"endpoint":"vpn.example.com","dns":["10.9.0.1"],"routes":[]}`); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	call(t, a, "PUT", "/v1/dns", dnsOn)
	call(t, a, "PUT", "/v1/dns", `{"enabled":false}`)
	if i, _ := a.loadInterface("wg1"); !i.UsesDNS() {
		t.Fatalf("%v", i.DNS)
	}
}

func TestDNSIsOfferedOnlyWithHostAccess(t *testing.T) {
	a, _, _ := newAgent(t)
	a.Full = false
	if code, _ := call(t, a, "GET", "/v1/dns", ""); code != http.StatusNotFound {
		t.Fatal(code)
	}
}

func TestDNSAnswersAreRead(t *testing.T) {
	question := dnsQuestion(7, "git.home.arpa", typeA)
	header := append([]byte{0, 7, 0x81, 0x80, 0, 1, 0, 2, 0, 0, 0, 0}, question[12:]...)
	msg := append(header,
		0xc0, 12, 0, 5, 0, 1, 0, 0, 0, 60, 0, 2, 0xc0, 12, // a CNAME, skipped
		0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 192, 168, 0, 21)
	answer, err := readDNSAnswer(msg)
	if err != nil || answer.Code != 0 || len(answer.Addrs) != 1 || answer.Addrs[0].String() != "192.168.0.21" {
		t.Fatalf("%+v %v", answer, err)
	}
	for n := 12; n < len(msg); n++ { // cut short anywhere, it is refused and never panics
		if _, err := readDNSAnswer(msg[:n]); err == nil {
			t.Fatalf("%d bytes are accepted", n)
		}
	}
}

// The records file keeps its shape: a change here breaks hosts that already have one.
func TestDNSFileFormat(t *testing.T) {
	raw := `{"enabled":true,"interfaces":["wg0"],"suffix":"home.arpa","upstreams":["192.168.0.1"],"records":[{"name":"git.home.arpa","address":"192.168.0.21","below":false,"comment":"","group":"","enabled":true}]}`
	var d hostadmin.DNS
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatal(err)
	}
	if out, _ := json.Marshal(d); string(out) != raw {
		t.Fatalf("%s", out)
	}
	// v0.14.0 wrote no groups.
	var old hostadmin.DNS
	if err := json.Unmarshal([]byte(strings.Replace(raw, `"group":"",`, "", 1)), &old); err != nil {
		t.Fatal(err)
	}
	if out, _ := json.Marshal(old); string(out) != raw {
		t.Fatalf("%s", out)
	}
}

func TestDNSGroupsLeaveTheServiceAlone(t *testing.T) {
	a, f, _ := newDNSAgent(t)
	call(t, a, "PUT", "/v1/dns", dnsOn)
	call(t, a, "POST", "/v1/dns/records", `{"records":[{"name":"git","address":"192.168.0.21","enabled":true},{"name":"nas","address":"192.168.0.20","enabled":true}]}`)
	f.calls = nil
	if code, answer := call(t, a, "POST", "/v1/dns/groups", `{"name":"Web/API","names":["git.home.arpa"]}`); code != 200 || f.ran("systemctl restart "+dnsUnit) {
		t.Fatalf("%d %v %v", code, answer, f.calls)
	}
	_, view := call(t, a, "GET", "/v1/dns", "")
	if r := view["records"].([]any); r[0].(map[string]any)["group"] != "Web/API" || r[1].(map[string]any)["group"] != "" {
		t.Fatalf("%v", r)
	}
	// Turning the group off changes what is answered, so the service has to know. A slash in the name is part of it.
	if code, answer := call(t, a, "PUT", "/v1/dns/groups/Web%2FAPI", `{"enabled":false}`); code != 200 || !f.ran("systemctl restart "+dnsUnit) {
		t.Fatalf("%d %v %v", code, answer, f.calls)
	}
	if d, _ := a.loadDNS(); d.Records[0].Enabled || !d.Records[1].Enabled {
		t.Fatalf("%+v", d.Records)
	}
	if code, answer := call(t, a, "DELETE", "/v1/dns/groups/Web%2FAPI", ""); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	if d, _ := a.loadDNS(); len(d.Records) != 2 || d.Records[0].Group != "" {
		t.Fatalf("%+v", d.Records)
	}
}
