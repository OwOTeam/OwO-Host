// Package firewall holds the inbound rules the panel manages and turns them into an nftables table
// (Linux) or a PowerShell script for Windows Firewall. It runs nothing itself.
//
// Both systems get the same meaning: a deny rule wins over an allow rule, and a packet no rule
// matches gets the default. Only inbound traffic to this host is filtered.
package firewall

import (
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"owohost/internal/hostadmin"
)

const (
	Accept = "accept"
	Drop   = "drop"

	Allow = "allow"
	Deny  = "deny"

	TCP = "tcp"
	UDP = "udp"
	Any = "any"

	maxRules   = 200
	maxPorts   = 15
	maxSources = 10
	maxComment = 60  // characters
	nftComment = 128 // bytes, nft's own limit

	// notInComment are the characters that could end the quoted string a comment goes into.
	// PowerShell takes the typographic single quotes for one too.
	notInComment = "\"'`\\$\u2018\u2019\u201A\u201B"
)

// Rule is one inbound rule. Empty Ports means every port, empty Source every address.
type Rule struct {
	ID       string `json:"id"`
	Action   string `json:"action"`
	Protocol string `json:"protocol"`
	Ports    string `json:"ports"`  // "22", "8000-8100" or "80,443"
	Source   string `json:"source"` // addresses or networks, comma separated
	Comment  string `json:"comment"`
	Enabled  bool   `json:"enabled"`
}

// Policy is the whole set the panel manages.
type Policy struct {
	DefaultInbound string `json:"defaultInbound"`
	Rules          []Rule `json:"rules"`
}

// Protected is an entrance that stays open while the default is drop, so the panel and the
// administrator's way in survive any change.
type Protected struct {
	Label    string `json:"label"`
	Protocol string `json:"protocol"` // tcp, udp or icmp
	Port     int    `json:"port,omitempty"`
	// Interface limits the entrance to one network interface; Linux only.
	Interface string `json:"interface,omitempty"`
}

func invalid(code, detail string) error {
	return &hostadmin.Error{Status: http.StatusBadRequest, Code: code, Detail: detail}
}

type portRange struct{ from, to int }

func (r portRange) String() string {
	if r.from == r.to {
		return strconv.Itoa(r.from)
	}
	return fmt.Sprintf("%d-%d", r.from, r.to)
}

func parsePorts(s string) ([]portRange, bool) {
	var out []portRange
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		a, b, isRange := strings.Cut(part, "-")
		from, err1 := strconv.Atoi(strings.TrimSpace(a))
		to := from
		var err2 error
		if isRange {
			to, err2 = strconv.Atoi(strings.TrimSpace(b))
		}
		if err1 != nil || err2 != nil || from < 1 || to > 65535 || from > to {
			return nil, false
		}
		out = append(out, portRange{from, to})
	}
	return out, len(out) > 0 && len(out) <= maxPorts
}

func parseSources(s string) ([]netip.Prefix, bool) {
	var out []netip.Prefix
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		p, err := netip.ParsePrefix(part)
		if err != nil {
			a, err := netip.ParseAddr(part)
			if err != nil || a.Zone() != "" {
				return nil, false
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		out = append(out, p.Masked())
	}
	return out, len(out) > 0 && len(out) <= maxSources
}

// Check validates the policy and puts ports and sources in their canonical spelling.
func (p *Policy) Check() error {
	if p.DefaultInbound != Accept && p.DefaultInbound != Drop {
		return invalid("default", "")
	}
	if len(p.Rules) > maxRules {
		return invalid("tooManyRules", strconv.Itoa(maxRules))
	}
	ids := map[string]bool{}
	for n := range p.Rules {
		r := &p.Rules[n]
		line := strconv.Itoa(n + 1)
		if r.ID == "" || len(r.ID) > 32 || ids[r.ID] || strings.ContainsFunc(r.ID, func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) }) {
			return invalid("ruleId", line)
		}
		ids[r.ID] = true
		if r.Action != Allow && r.Action != Deny {
			return invalid("action", line)
		}
		if r.Protocol != TCP && r.Protocol != UDP && r.Protocol != Any {
			return invalid("protocol", line)
		}
		if r.Ports = strings.TrimSpace(r.Ports); r.Ports != "" {
			ports, ok := parsePorts(r.Ports)
			if !ok {
				return invalid("ports", line)
			}
			r.Ports = join(ports)
		}
		if r.Source = strings.TrimSpace(r.Source); r.Source != "" {
			sources, ok := parseSources(r.Source)
			if !ok {
				return invalid("source", line)
			}
			r.Source = join(sources)
		}
		// The comment goes into quoted strings in both renderings, so quotes and control
		// characters are refused rather than escaped.
		if utf8.RuneCountInString(r.Comment) > maxComment || len(r.Comment) > nftComment || !utf8.ValidString(r.Comment) || strings.ContainsAny(r.Comment, notInComment) || strings.ContainsFunc(r.Comment, unicode.IsControl) {
			return invalid("comment", line)
		}
		if r.Ports == "" && r.Source == "" && r.Action == Deny && r.Protocol == Any {
			return invalid("denyAll", line) // that is the default "drop", said clearly
		}
	}
	return nil
}

// CheckSaved is Check for a policy read from disk. Earlier versions accepted longer comments and
// typographic quotes; those are cut down to what is allowed now instead of losing the rules.
func (p *Policy) CheckSaved() error {
	for n := range p.Rules {
		c := strings.Map(func(r rune) rune {
			if strings.ContainsRune("\u2018\u2019\u201A\u201B", r) {
				return -1
			}
			return r
		}, p.Rules[n].Comment)
		for len(c) > nftComment {
			_, size := utf8.DecodeLastRuneInString(c)
			c = c[:len(c)-size]
		}
		p.Rules[n].Comment = c
	}
	return p.Check()
}

func join[T fmt.Stringer](items []T) string {
	parts := make([]string, len(items))
	for n, v := range items {
		parts[n] = v.String()
	}
	return strings.Join(parts, ",")
}

// ordered lists the enabled rules, deny rules first so that they win.
func (p Policy) ordered() []Rule {
	var out []Rule
	for _, action := range []string{Deny, Allow} {
		for _, r := range p.Rules {
			if r.Enabled && r.Action == action {
				out = append(out, r)
			}
		}
	}
	return out
}

// Table is the name of the panel's own nftables table. OldTable is its name before the rename to
// OwO! Host; the helper moves it once (see agent.MigrateOldNames).
const (
	Table    = "owohost"
	OldTable = "owovm"
)

// Nftables renders the table as one nft script. Loading it replaces the table in one transaction:
// the first two lines make sure there is a table to delete.
func (p Policy) Nftables(keep []Protected) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Written by OwO! Host; edits here are replaced. Use the panel's firewall page.\ntable inet %[1]s\ndelete table inet %[1]s\n", Table)
	fmt.Fprintf(&b, "table inet %s {\n\tchain input {\n\t\ttype filter hook input priority filter - 10; policy accept;\n", Table)
	b.WriteString("\t\tct state established,related accept\n\t\tiif \"lo\" accept\n")
	for _, r := range p.ordered() {
		verdict := "accept"
		if r.Action == Deny {
			verdict = "drop"
		}
		protocols := []string{r.Protocol}
		if r.Protocol == Any && r.Ports != "" {
			protocols = []string{TCP, UDP}
		}
		families := []string{""}
		if r.Source != "" {
			families = nil
			sources, _ := parseSources(r.Source)
			for _, fam := range []struct {
				name string
				v4   bool
			}{{"ip", true}, {"ip6", false}} {
				var set []string
				for _, s := range sources {
					if s.Addr().Is4() == fam.v4 {
						set = append(set, s.String())
					}
				}
				if len(set) > 0 {
					families = append(families, fam.name+" saddr { "+strings.Join(set, ", ")+" } ")
				}
			}
		}
		for _, from := range families {
			for _, proto := range protocols {
				match := from
				switch {
				case r.Ports != "":
					match += proto + " dport { " + strings.ReplaceAll(r.Ports, ",", ", ") + " } "
				case proto != Any:
					match += "meta l4proto " + proto + " "
				}
				fmt.Fprintf(&b, "\t\t%scounter %s comment \"%s\"\n", match, verdict, label(r))
			}
		}
	}
	if p.DefaultInbound == Drop {
		for _, k := range keep {
			switch {
			case k.Protocol == "icmp":
				b.WriteString("\t\tmeta l4proto { icmp, ipv6-icmp } accept comment \"" + k.Label + "\"\n")
			default:
				from := ""
				if k.Interface != "" {
					from = fmt.Sprintf("iifname %q ", k.Interface)
				}
				fmt.Fprintf(&b, "\t\t%s%s dport %d accept comment \"%s\"\n", from, k.Protocol, k.Port, k.Label)
			}
		}
		b.WriteString("\t\tcounter drop comment \"default\"\n")
	}
	b.WriteString("\t}\n}\n")
	return b.String()
}

func label(r Rule) string {
	if r.Comment != "" {
		return r.Comment
	}
	return r.ID
}

// Group is the Windows Firewall group that holds the panel's rules. Rules left in OldGroup from
// before the rename are removed whenever the group is rewritten.
const (
	Group    = "OwO! Host"
	OldGroup = "OwO! VM"
)

func psList(s string) string {
	var parts []string
	for _, v := range strings.Split(s, ",") {
		parts = append(parts, "'"+v+"'")
	}
	return "@(" + strings.Join(parts, ",") + ")"
}

// PowerShell renders a script that replaces the group's rules and sets the default inbound action
// of every profile. Windows keeps the rules across restarts itself.
func (p Policy) PowerShell(keep []Protected) string {
	var b strings.Builder
	b.WriteString("$ErrorActionPreference = 'Stop'\n")
	for _, g := range []string{Group, OldGroup} {
		fmt.Fprintf(&b, "Get-NetFirewallRule -Group '%s' -ErrorAction SilentlyContinue | Remove-NetFirewallRule\n", g)
	}
	rule := func(name, action, proto, ports, source string) {
		fmt.Fprintf(&b, "New-NetFirewallRule -Group '%s' -DisplayName '%s: %s' -Direction Inbound -Profile Any -Action %s -Protocol %s", Group, Group, name, action, proto)
		if ports != "" {
			b.WriteString(" -LocalPort " + psList(ports))
		}
		if source != "" {
			b.WriteString(" -RemoteAddress " + psList(source))
		}
		b.WriteString(" | Out-Null\n")
	}
	for _, r := range p.ordered() {
		action := "Allow"
		if r.Action == Deny {
			action = "Block"
		}
		protocols := []string{r.Protocol}
		if r.Protocol == Any && r.Ports != "" {
			protocols = []string{TCP, UDP}
		}
		for _, proto := range protocols {
			name := strings.ToUpper(proto)
			if proto == Any {
				name = "Any"
			}
			rule(label(r), action, name, r.Ports, r.Source)
		}
	}
	if p.DefaultInbound == Drop {
		for _, k := range keep {
			if k.Protocol == "icmp" {
				rule(k.Label, "Allow", "ICMPv4", "", "")
				rule(k.Label, "Allow", "ICMPv6", "", "")
				continue
			}
			rule(k.Label, "Allow", strings.ToUpper(k.Protocol), strconv.Itoa(k.Port), "")
		}
	}
	action := "Allow"
	if p.DefaultInbound == Drop {
		action = "Block"
	}
	fmt.Fprintf(&b, "Set-NetFirewallProfile -Profile Domain,Private,Public -DefaultInboundAction %s\n", action)
	return b.String()
}

// Risky says which enabled deny rules close a protected entrance for everyone, so the page can ask
// before saving.
func (p Policy) Risky(keep []Protected) []string {
	var out []string
	for _, r := range p.Rules {
		if !r.Enabled || r.Action != Deny || r.Source != "" {
			continue
		}
		ports, _ := parsePorts(r.Ports)
		for _, k := range keep {
			if k.Port == 0 || (r.Protocol != Any && r.Protocol != k.Protocol) {
				continue
			}
			if r.Ports == "" || slices.ContainsFunc(ports, func(pr portRange) bool { return k.Port >= pr.from && k.Port <= pr.to }) {
				out = append(out, k.Label)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
