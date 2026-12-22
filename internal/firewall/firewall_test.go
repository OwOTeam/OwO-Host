package firewall

import (
	"strings"
	"testing"

	"owohost/internal/hostadmin"
)

func rule(id, action, proto, ports, source string) Rule {
	return Rule{ID: id, Action: action, Protocol: proto, Ports: ports, Source: source, Enabled: true}
}

var keep = []Protected{{Label: "panel", Protocol: TCP, Port: 8780}, {Label: "ssh", Protocol: TCP, Port: 22}, {Label: "icmp", Protocol: "icmp"}}

func TestCheckCanonicalisesAndRefuses(t *testing.T) {
	p := Policy{DefaultInbound: Accept, Rules: []Rule{rule("a1", Allow, TCP, " 443, 8000 - 8100 ", "192.168.0.7, 10.0.0.0/8, fd00::/8")}}
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	if p.Rules[0].Ports != "443,8000-8100" || p.Rules[0].Source != "192.168.0.7/32,10.0.0.0/8,fd00::/8" {
		t.Fatalf("%+v", p.Rules[0])
	}
	for label, r := range map[string]Rule{
		"action":   rule("x", "reject", TCP, "", ""),
		"protocol": rule("x", Allow, "icmp", "", ""),
		"ports":    rule("x", Allow, TCP, "70000", ""),
		"backward": rule("x", Allow, TCP, "90-80", ""),
		"source":   rule("x", Allow, TCP, "", "example.com"),
		"comment":  {ID: "x", Action: Allow, Protocol: TCP, Comment: `a" ; drop`},
		"denyAll":  rule("x", Deny, Any, "", ""),
		"id":       rule("bad id", Allow, TCP, "", ""),
	} {
		p := Policy{DefaultInbound: Accept, Rules: []Rule{r}}
		if err := p.Check(); hostadmin.AsError(err) == nil {
			t.Errorf("%s accepted", label)
		}
	}
	dup := Policy{DefaultInbound: Drop, Rules: []Rule{rule("a", Allow, TCP, "1", ""), rule("a", Allow, TCP, "2", "")}}
	if dup.Check() == nil {
		t.Fatal("ids are unique")
	}
	if (&Policy{DefaultInbound: "open"}).Check() == nil {
		t.Fatal("default")
	}
}

func TestNftablesPutsDenyFirstAndKeepsTheWayIn(t *testing.T) {
	p := Policy{DefaultInbound: Drop, Rules: []Rule{
		rule("allowweb", Allow, TCP, "80,443", ""),
		rule("nolan", Deny, Any, "", "192.168.5.0/24,fd00::/8"),
		rule("dns", Allow, Any, "53", "10.0.0.0/8"),
		{ID: "off", Action: Allow, Protocol: TCP, Ports: "9999"},
	}}
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	text := p.Nftables(keep)
	for _, want := range []string{
		"table inet owohost\ndelete table inet owohost\n",
		"priority filter - 10; policy accept;",
		"ct state established,related accept",
		`ip saddr { 192.168.5.0/24 } counter drop comment "nolan"`,
		`ip6 saddr { fd00::/8 } counter drop comment "nolan"`,
		`tcp dport { 80, 443 } counter accept`,
		`ip saddr { 10.0.0.0/8 } tcp dport { 53 } counter accept`,
		`ip saddr { 10.0.0.0/8 } udp dport { 53 } counter accept`,
		`tcp dport 8780 accept comment "panel"`,
		`meta l4proto { icmp, ipv6-icmp } accept`,
		"counter drop comment \"default\"\n\t}\n}\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if strings.Index(text, "nolan") > strings.Index(text, "allowweb") {
		t.Fatal("deny rules come first so they win")
	}
	if strings.Contains(text, "9999") {
		t.Fatal("a disabled rule is left out")
	}
	open := Policy{DefaultInbound: Accept}.Nftables(keep)
	if strings.Contains(open, "8780") || strings.Contains(open, "counter drop") {
		t.Fatalf("with the default accept nothing is kept or dropped:\n%s", open)
	}
}

func TestPowerShellReplacesTheGroup(t *testing.T) {
	p := Policy{DefaultInbound: Drop, Rules: []Rule{rule("web", Allow, Any, "443", "10.0.0.0/8"), rule("smb", Deny, TCP, "445", "")}}
	p.Rules[0].Comment = "网页"
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	text := p.PowerShell(keep)
	for _, want := range []string{
		"Get-NetFirewallRule -Group 'OwO! Host' -ErrorAction SilentlyContinue | Remove-NetFirewallRule",
		"-DisplayName 'OwO! Host: smb' -Direction Inbound -Profile Any -Action Block -Protocol TCP -LocalPort @('445')",
		"-DisplayName 'OwO! Host: 网页' -Direction Inbound -Profile Any -Action Allow -Protocol TCP -LocalPort @('443') -RemoteAddress @('10.0.0.0/8')",
		"-Action Allow -Protocol UDP -LocalPort @('443')",
		"-DisplayName 'OwO! Host: panel' -Direction Inbound -Profile Any -Action Allow -Protocol TCP -LocalPort @('8780')",
		"-Protocol ICMPv6",
		"Set-NetFirewallProfile -Profile Domain,Private,Public -DefaultInboundAction Block",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
}

func TestRiskyNamesTheEntrancesADenyCloses(t *testing.T) {
	p := Policy{Rules: []Rule{rule("a", Deny, TCP, "20-25", ""), rule("b", Deny, Any, "8780", "10.0.0.1"), rule("c", Deny, UDP, "22", "")}}
	if got := p.Risky(keep); len(got) != 1 || got[0] != "ssh" {
		t.Fatalf("%v", got)
	}
}

// A comment goes into a quoted string: PowerShell also ends one at a typographic quote, and nft takes
// 128 bytes at most.
func TestCommentsFitBothFirewalls(t *testing.T) {
	policy := func(comment string) Policy {
		r := rule("x", Allow, TCP, "443", "")
		r.Comment = comment
		return Policy{DefaultInbound: Accept, Rules: []Rule{r}}
	}
	for _, good := range []string{"远程桌面呢", "“web” server", strings.Repeat("a", 60), strings.Repeat("网", 42)} {
		if p := policy(good); p.Check() != nil {
			t.Errorf("%q refused", good)
		}
	}
	for _, bad := range []string{"a’;calc;#", "a‘b", "a‚b", "a‛b", "a'b", strings.Repeat("网", 43), strings.Repeat("a", 61), "a\xffb"} {
		if p := policy(bad); hostadmin.AsError(p.Check()) == nil || hostadmin.AsError(p.Check()).Code != "comment" {
			t.Errorf("%q accepted", bad)
		}
	}
	// Rules saved by an earlier version are kept, with the comment cut down.
	for before, after := range map[string]string{"Bob’s PC": "Bobs PC", strings.Repeat("网", 60): strings.Repeat("网", 42)} {
		p := policy(before)
		if err := p.CheckSaved(); err != nil || p.Rules[0].Comment != after {
			t.Errorf("%q: %v %q", before, err, p.Rules[0].Comment)
		}
	}
	p := policy("")
	p.Rules[0].Protocol = "tcp; evil"
	if p.CheckSaved() == nil {
		t.Error("everything else is checked as in a request")
	}
}
