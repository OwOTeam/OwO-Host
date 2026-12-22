package hostadmin

import (
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DNS is the internal DNS: names the panel keeps for the devices connected to its WireGuard
// interfaces. The helper keeps it as JSON and writes dnsmasq's configuration from it.
type DNS struct {
	Enabled    bool         `json:"enabled"`
	Interfaces []string     `json:"interfaces"` // WireGuard interfaces it answers on
	Suffix     string       `json:"suffix"`     // names below it never leave the host
	Upstreams  []netip.Addr `json:"upstreams"`  // servers asked for every other name
	Records    []DNSRecord  `json:"records"`
}

// DNSRecord gives one name its addresses. The name is unique and identifies the record.
type DNSRecord struct {
	Name     string     `json:"name"`
	Address  netip.Addr `json:"address,omitzero"`
	Address6 netip.Addr `json:"address6,omitzero"`
	Below    bool       `json:"below"` // also every name below it
	Comment  string     `json:"comment"`
	Group    string     `json:"group"` // only orders the page; empty for none
	Enabled  bool       `json:"enabled"`
}

// NewDNSRecord is a record as the page sends it.
type NewDNSRecord struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	Address6 string `json:"address6"`
	Below    bool   `json:"below"`
	Comment  string `json:"comment"`
	Group    string `json:"group"`
	Enabled  bool   `json:"enabled"`
}

const (
	// DefaultDNSSuffix is reserved for home networks (RFC 8375).
	DefaultDNSSuffix = "home.arpa"
	maxDNSRecords    = 300
	maxDNSUpstreams  = 4
	maxDNSName       = 253
	maxDNSGroup      = 30
)

func dnsInvalid(code, detail string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: code, Detail: detail}
}

// tidyName is a name in lower case without the dot that may end it.
func tidyName(s string) string { return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".") }

// validDNSName accepts host names. One whose last label is a number would read as an address.
func validDNSName(name string) bool {
	last := name[strings.LastIndexByte(name, '.')+1:]
	return len(name) <= maxDNSName && hostName.MatchString(name) && strings.ContainsFunc(last, unicode.IsLetter)
}

// under says whether name is parent or below it.
func under(name, parent string) bool { return name == parent || strings.HasSuffix(name, "."+parent) }

// ParseDNSSuffix checks the suffix. "local" belongs to mDNS: devices would never ask for it here.
func ParseDNSSuffix(text string) (string, error) {
	s := tidyName(text)
	if !validDNSName(s) || under(s, "local") || under(s, "localhost") {
		return "", invalid("suffix")
	}
	return s, nil
}

// ParseDNSUpstreams checks the servers for other names. own are this host's addresses: asking
// itself would go round in circles.
func ParseDNSUpstreams(texts []string, own []netip.Addr) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, text := range texts {
		if text = strings.TrimSpace(text); text == "" {
			continue
		}
		a, err := netip.ParseAddr(text)
		if err != nil || !usableAddress(a) || slices.Contains(own, a) {
			return nil, dnsInvalid("upstream", text)
		}
		if !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	if len(out) == 0 || len(out) > maxDNSUpstreams {
		return nil, invalid("upstream")
	}
	return out, nil
}

// usableAddress is one another device can be reached at.
func usableAddress(a netip.Addr) bool {
	return a.IsValid() && a.Zone() == "" && !a.Is4In6() && a.IsGlobalUnicast()
}

// Check turns the request into a record. A name without a dot gets the suffix.
func (n NewDNSRecord) Check(suffix string) (DNSRecord, error) {
	name := tidyName(n.Name)
	if name != "" && !strings.Contains(name, ".") && name != suffix {
		name += "." + suffix
	}
	if !validDNSName(name) || under(name, "localhost") || under(name, "local") {
		return DNSRecord{}, dnsInvalid("name", n.Name)
	}
	r := DNSRecord{Name: name, Below: n.Below, Comment: strings.TrimSpace(n.Comment), Enabled: n.Enabled}
	var err error
	if text := strings.TrimSpace(n.Address); text != "" {
		if r.Address, err = netip.ParseAddr(text); err != nil || !r.Address.Is4() || !usableAddress(r.Address) {
			return DNSRecord{}, dnsInvalid("address", name)
		}
	}
	if text := strings.TrimSpace(n.Address6); text != "" {
		if r.Address6, err = netip.ParseAddr(text); err != nil || !r.Address6.Is6() || !usableAddress(r.Address6) {
			return DNSRecord{}, dnsInvalid("address", name)
		}
	}
	if !r.Address.IsValid() && !r.Address6.IsValid() {
		return DNSRecord{}, dnsInvalid("address", name)
	}
	if utf8.RuneCountInString(r.Comment) > 60 || strings.ContainsFunc(r.Comment, unicode.IsControl) {
		return DNSRecord{}, dnsInvalid("comment", name)
	}
	if r.Group = strings.TrimSpace(n.Group); r.Group != "" && !validDNSGroup(r.Group) {
		return DNSRecord{}, dnsInvalid("group", n.Group)
	}
	return r, nil
}

// validDNSGroup accepts any short text. "." and ".." would get lost in a request's path.
func validDNSGroup(name string) bool {
	return name != "" && name != "." && name != ".." && utf8.RuneCountInString(name) <= maxDNSGroup && !strings.ContainsFunc(name, unicode.IsControl)
}

// Addresses are the record's one or two addresses.
func (r DNSRecord) Addresses() []netip.Addr {
	var out []netip.Addr
	for _, a := range []netip.Addr{r.Address, r.Address6} {
		if a.IsValid() {
			out = append(out, a)
		}
	}
	return out
}

func (d DNS) index(name string) int {
	return slices.IndexFunc(d.Records, func(r DNSRecord) bool { return r.Name == name })
}

// Add adds all the records or none of them.
func (d *DNS) Add(list []NewDNSRecord) error {
	next := slices.Clone(d.Records)
	for _, n := range list {
		r, err := n.Check(d.Suffix)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(next, func(o DNSRecord) bool { return o.Name == r.Name }) {
			return &Error{Status: http.StatusConflict, Code: "duplicate", Detail: r.Name}
		}
		next = append(next, r)
	}
	if len(list) == 0 {
		return invalid("invalid")
	}
	if len(next) > maxDNSRecords {
		return dnsInvalid("tooMany", fmt.Sprint(maxDNSRecords))
	}
	d.Records = next
	d.sort()
	return nil
}

// Change replaces the record called name; the new one may have another name.
func (d *DNS) Change(name string, n NewDNSRecord) error {
	i := d.index(name)
	if i < 0 {
		return Fail(http.StatusNotFound, "notFound")
	}
	r, err := n.Check(d.Suffix)
	if err != nil {
		return err
	}
	if j := d.index(r.Name); j >= 0 && j != i {
		return &Error{Status: http.StatusConflict, Code: "duplicate", Detail: r.Name}
	}
	d.Records = slices.Clone(d.Records)
	d.Records[i] = r
	d.sort()
	return nil
}

// Remove deletes the record called name.
func (d *DNS) Remove(name string) error {
	i := d.index(name)
	if i < 0 {
		return Fail(http.StatusNotFound, "notFound")
	}
	d.Records = slices.Delete(slices.Clone(d.Records), i, i+1)
	return nil
}

// DNSGroupChange changes a group: another name, exactly these records, or all of them on or off.
// What is left out stays as it is. A group is nothing but the name its records carry.
type DNSGroupChange struct {
	Name    string   `json:"name"`
	Names   []string `json:"names"`
	Enabled *bool    `json:"enabled"`
}

func (d DNS) hasGroup(name string) bool {
	return slices.ContainsFunc(d.Records, func(r DNSRecord) bool { return r.Group == name })
}

// AddGroup puts the records called names into a new group, out of the ones they were in.
func (d *DNS) AddGroup(group string, names []string) error {
	group = strings.TrimSpace(group)
	if !validDNSGroup(group) {
		return dnsInvalid("group", group)
	}
	if d.hasGroup(group) {
		return &Error{Status: http.StatusConflict, Code: "groupExists", Detail: group}
	}
	return d.fill(group, names)
}

// fill makes the records called names the only ones in the group.
func (d *DNS) fill(group string, names []string) error {
	if len(names) == 0 {
		return invalid("groupEmpty")
	}
	next := slices.Clone(d.Records)
	for i := range next {
		if next[i].Group == group {
			next[i].Group = ""
		}
	}
	for _, name := range names {
		i := d.index(name)
		if i < 0 {
			return &Error{Status: http.StatusNotFound, Code: "notFound", Detail: name}
		}
		next[i].Group = group
	}
	d.Records = next
	return nil
}

// ChangeGroup changes the group and its records, or nothing when any part of it is refused.
func (d *DNS) ChangeGroup(group string, c DNSGroupChange) error {
	if group == "" || !d.hasGroup(group) {
		return Fail(http.StatusNotFound, "groupGone")
	}
	next := *d
	if c.Names != nil {
		if err := next.fill(group, c.Names); err != nil {
			return err
		}
	}
	to := group
	if c.Name = strings.TrimSpace(c.Name); c.Name != "" && c.Name != group {
		if !validDNSGroup(c.Name) {
			return dnsInvalid("group", c.Name)
		}
		if next.hasGroup(c.Name) {
			return &Error{Status: http.StatusConflict, Code: "groupExists", Detail: c.Name}
		}
		to = c.Name
	}
	next.Records = slices.Clone(next.Records)
	for i := range next.Records {
		if r := &next.Records[i]; r.Group == group {
			r.Group = to
			if c.Enabled != nil {
				r.Enabled = *c.Enabled
			}
		}
	}
	*d = next
	return nil
}

// RemoveGroup dissolves the group; its records stay.
func (d *DNS) RemoveGroup(group string) error {
	if group == "" || !d.hasGroup(group) {
		return Fail(http.StatusNotFound, "groupGone")
	}
	d.Records = slices.Clone(d.Records)
	for i := range d.Records {
		if d.Records[i].Group == group {
			d.Records[i].Group = ""
		}
	}
	return nil
}

func (d *DNS) sort() {
	slices.SortFunc(d.Records, func(a, b DNSRecord) int { return strings.Compare(a.Name, b.Name) })
}

// SetSuffix changes the suffix and moves the records below the old one along.
func (d *DNS) SetSuffix(suffix string) error {
	next := slices.Clone(d.Records)
	names := map[string]bool{}
	for i := range next {
		if d.Suffix != "" && under(next[i].Name, d.Suffix) {
			next[i].Name = strings.TrimSuffix(next[i].Name, d.Suffix) + suffix
		}
		if !validDNSName(next[i].Name) {
			return dnsInvalid("name", next[i].Name)
		}
		if names[next[i].Name] {
			return &Error{Status: http.StatusConflict, Code: "duplicate", Detail: next[i].Name}
		}
		names[next[i].Name] = true
	}
	d.Suffix, d.Records = suffix, next
	d.sort()
	return nil
}

// Public says whether the name lies outside the suffix, so the record replaces what the internet says.
func (d DNS) Public(name string) bool { return !under(name, d.Suffix) }

// above is the enabled record that covers the names below name: the nearest one that includes
// everything below it. The suffix is a border: a record above it does not reach inside.
func (d DNS) above(name string) *DNSRecord {
	var best *DNSRecord
	for i := range d.Records {
		r := &d.Records[i]
		if !r.Enabled || !r.Below || r.Name == name || !under(name, r.Name) || (!d.Public(name) && d.Public(r.Name)) {
			continue
		}
		if best == nil || len(r.Name) > len(best.Name) {
			best = r
		}
	}
	return best
}

// Match is the enabled record that answers for name, or nil.
func (d DNS) Match(name string) *DNSRecord {
	if i := d.index(name); i >= 0 && d.Records[i].Enabled {
		return &d.Records[i]
	}
	return d.above(name)
}

// FullName reads a name typed for a lookup the way a record's name is read.
func (d DNS) FullName(text string) (string, error) {
	name := tidyName(text)
	if name != "" && !strings.Contains(name, ".") && name != d.Suffix {
		name += "." + d.Suffix
	}
	if !validDNSName(name) {
		return "", dnsInvalid("name", text)
	}
	return name, nil
}

// Config is dnsmasq's configuration. Every part of it was parsed before, so nothing here can add a
// line of its own; comments stay out of it.
func (d DNS) Config() string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("# Written by OwO! Host from its own records; edits here are replaced. Use the panel.")
	line("no-resolv\nno-hosts\nbind-dynamic\nexcept-interface=lo")
	for _, i := range d.Interfaces {
		line("interface=%s", i)
	}
	for _, u := range d.Upstreams {
		line("server=%s", u)
	}
	line("local=/%s/", d.Suffix)
	// Tells Firefox not to turn on its own secure DNS by default.
	line("address=/use-application-dns.net/")
	// covers answers for pattern with r's addresses; "local" makes the family it lacks empty.
	covers := func(pattern string, r *DNSRecord) {
		for _, a := range r.Addresses() {
			line("address=/%s/%s", pattern, a)
		}
		line("local=/%s/", pattern)
	}
	for i := range d.Records {
		r := &d.Records[i]
		if !r.Enabled {
			continue
		}
		if r.Below {
			covers(r.Name, r)
			continue
		}
		line("host-record=%s,%s", r.Name, joinPlain(r.Addresses()))
		// Without "local" the address family the record lacks would come from the internet, and
		// devices would go there. It also covers the names below, so those are sent on again.
		line("local=/%s/", r.Name)
		if parent := d.above(r.Name); parent != nil {
			covers("*."+r.Name, parent)
		} else if d.Public(r.Name) {
			line("server=/*.%s/#", r.Name)
		}
	}
	return b.String()
}

func joinPlain(addrs []netip.Addr) string {
	parts := make([]string, len(addrs))
	for i, a := range addrs {
		parts[i] = a.String()
	}
	return strings.Join(parts, ",")
}

// UsesDNS says whether the interface's clients are told to ask the server itself.
func (i Interface) UsesDNS() bool { return slices.Contains(i.DNS, i.Address.Addr()) }

// SetDNS points the interface's client configurations at the server, and makes sure they send it
// there, or back at upstreams. It reports whether anything changed.
func (i *Interface) SetDNS(on bool, upstreams []netip.Addr) bool {
	server := i.Address.Addr()
	if !on {
		if !i.UsesDNS() {
			return false
		}
		i.DNS = slices.Clone(upstreams)
		return true
	}
	changed := !slices.Equal(i.DNS, []netip.Addr{server})
	i.DNS = []netip.Addr{server}
	if !i.Routed(server) {
		i.Routes = append(slices.Clone(i.Routes), netip.PrefixFrom(server, server.BitLen()))
		changed = true
	}
	return changed
}

// Routed says whether clients send traffic for a through the tunnel.
func (i Interface) Routed(a netip.Addr) bool {
	return slices.ContainsFunc(i.Routes, func(p netip.Prefix) bool { return p.Contains(a) })
}

// Reaches says whether the interface's clients can get to a: it is routed into the tunnel, and lies
// in it, is this host (own), or the host forwards to the LAN.
func (i Interface) Reaches(a netip.Addr, own []netip.Addr) bool {
	return i.Routed(a) && (i.Gateway != nil || i.Address.Masked().Contains(a) || i.Address6.Masked().Contains(a) || slices.Contains(own, a))
}
