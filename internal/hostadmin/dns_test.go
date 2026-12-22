package hostadmin

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func testDNS(t *testing.T, records ...NewDNSRecord) DNS {
	t.Helper()
	d := DNS{Enabled: true, Interfaces: []string{"wg0"}, Suffix: DefaultDNSSuffix, Upstreams: []netip.Addr{netip.MustParseAddr("192.168.0.1")}}
	for i := range records {
		records[i].Enabled = true
	}
	if err := d.Add(records); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDNSConfigAnswersOnlyWhatTheRecordsSay(t *testing.T) {
	d := testDNS(t,
		NewDNSRecord{Name: "git", Address: "192.168.0.21", Comment: "no-hosts\\nserver=evil"},
		NewDNSRecord{Name: "NAS.home.arpa.", Address: "192.168.0.20", Address6: "fd00::20", Below: true},
		NewDNSRecord{Name: "backup.nas.home.arpa", Address: "192.168.0.99"},
		NewDNSRecord{Name: "www.example.com", Address: "192.168.0.22"},
		NewDNSRecord{Name: "app.example.com", Address: "192.168.0.23", Below: true},
	)
	off := NewDNSRecord{Name: "old", Address: "192.168.0.50"}
	if err := d.Add([]NewDNSRecord{off}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(d.Config(), "\n")
	for _, want := range []string{
		"interface=wg0", "except-interface=lo", "server=192.168.0.1", "local=/home.arpa/",
		"host-record=git.home.arpa,192.168.0.21", "local=/git.home.arpa/",
		"address=/nas.home.arpa/192.168.0.20", "address=/nas.home.arpa/fd00::20",
		// Names below an exact record keep the address of the record above it.
		"host-record=backup.nas.home.arpa,192.168.0.99", "address=/*.backup.nas.home.arpa/192.168.0.20", "local=/*.backup.nas.home.arpa/",
		// A replaced public name does not fall back to its public IPv6 address; the names below do.
		"host-record=www.example.com,192.168.0.22", "local=/www.example.com/", "server=/*.www.example.com/#",
		"address=/app.example.com/192.168.0.23", "local=/app.example.com/",
	} {
		if !slices.Contains(lines, want) {
			t.Errorf("missing %q in\n%s", want, d.Config())
		}
	}
	for _, never := range []string{"evil", "old.home.arpa", "server=/*.git.home.arpa/#", "server=/*.app.example.com/#"} {
		if strings.Contains(d.Config(), never) {
			t.Errorf("%q must not appear in\n%s", never, d.Config())
		}
	}
}

func TestDNSMatch(t *testing.T) {
	d := testDNS(t,
		NewDNSRecord{Name: "nas", Address: "192.168.0.20", Below: true},
		NewDNSRecord{Name: "git", Address: "192.168.0.21"},
		NewDNSRecord{Name: "x.nas.home.arpa", Address: "192.168.0.22"},
	)
	for name, want := range map[string]string{
		"nas.home.arpa": "nas.home.arpa", "a.b.nas.home.arpa": "nas.home.arpa", "x.nas.home.arpa": "x.nas.home.arpa",
		"y.x.nas.home.arpa": "nas.home.arpa", "git.home.arpa": "git.home.arpa", "a.git.home.arpa": "", "xnas.home.arpa": "",
	} {
		got := ""
		if r := d.Match(name); r != nil {
			got = r.Name
		}
		if got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	// The suffix is a border: a record for the domain above it does not answer inside.
	d = DNS{Suffix: "home.example.com"}
	if err := d.Add([]NewDNSRecord{{Name: "example.com", Address: "192.168.0.9", Below: true, Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	if d.Match("new.home.example.com") != nil || d.Match("www.example.com") == nil {
		t.Fatal("the suffix keeps names of its own")
	}
}

func TestDNSRecordsAreChecked(t *testing.T) {
	for want, list := range map[string][]NewDNSRecord{
		"name": {{Name: "", Address: "10.0.0.1"}, {Name: "a b", Address: "10.0.0.1"}, {Name: "a/b.example.com", Address: "10.0.0.1"}, {Name: "a\nserver=1.1.1.1", Address: "10.0.0.1"},
			{Name: "printer.local", Address: "10.0.0.1"}, {Name: "192.168.0.1", Address: "10.0.0.1"}, {Name: "名字.home.arpa", Address: "10.0.0.1"}, {Name: "*.home.arpa", Address: "10.0.0.1"}},
		"address": {{Name: "a"}, {Name: "a", Address: "127.0.0.1"}, {Name: "a", Address: "0.0.0.0"}, {Name: "a", Address: "fd00::1"}, {Name: "a", Address6: "10.0.0.1"}, {Name: "a", Address6: "fe80::1"},
			{Name: "a", Address: "255.255.255.255"}, {Name: "a", Address: "224.0.0.1"}, {Name: "a", Address6: "::ffff:10.0.0.1"}},
		"comment": {{Name: "a", Address: "10.0.0.1", Comment: strings.Repeat("字", 61)}},
		"group":   {{Name: "a", Address: "10.0.0.1", Group: strings.Repeat("组", 31)}, {Name: "a", Address: "10.0.0.1", Group: "a\nb"}, {Name: "a", Address: "10.0.0.1", Group: ".."}},
	} {
		for _, n := range list {
			if _, err := n.Check(DefaultDNSSuffix); AsError(err) == nil || AsError(err).Code != want {
				t.Errorf("%+v: %v, want %s", n, err, want)
			}
		}
	}
	d := testDNS(t, NewDNSRecord{Name: "a", Address: "10.0.0.1"})
	// An import is added as a whole or not at all.
	if err := d.Add([]NewDNSRecord{{Name: "b", Address: "10.0.0.2"}, {Name: "A.home.arpa", Address: "10.0.0.3"}}); AsError(err).Code != "duplicate" || len(d.Records) != 1 {
		t.Fatalf("%v %v", err, d.Records)
	}
	if err := d.Change("a.home.arpa", NewDNSRecord{Name: "c", Address: "10.0.0.4"}); err != nil || d.Records[0].Name != "c.home.arpa" {
		t.Fatalf("%v %v", err, d.Records)
	}
	if err := d.Remove("a.home.arpa"); AsError(err).Code != "notFound" {
		t.Fatal(err)
	}
}

func TestDNSSuffixTakesItsRecordsAlong(t *testing.T) {
	d := testDNS(t, NewDNSRecord{Name: "nas", Address: "10.0.0.1"}, NewDNSRecord{Name: "www.example.com", Address: "10.0.0.2"})
	if err := d.SetSuffix("lan.example.org"); err != nil {
		t.Fatal(err)
	}
	if d.Match("nas.lan.example.org") == nil || d.Match("www.example.com") == nil || d.Match("nas.home.arpa") != nil {
		t.Fatalf("%v", d.Records)
	}
	for _, bad := range []string{"", "local", "my.local", "localhost", "-x", "a..b", "10.0", strings.Repeat("a.", 130) + "b"} {
		if _, err := ParseDNSSuffix(bad); err == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
	if s, err := ParseDNSSuffix("Home.Example.com."); err != nil || s != "home.example.com" {
		t.Fatal(s, err)
	}
}

func TestDNSUpstreamsNeverLoop(t *testing.T) {
	own := []netip.Addr{netip.MustParseAddr("192.168.0.15"), netip.MustParseAddr("10.8.0.1")}
	for _, bad := range [][]string{nil, {"dns.example"}, {"127.0.0.53"}, {"0.0.0.0"}, {"192.168.0.15"}, {"192.168.0.1", "10.8.0.1"}, {"1.1.1.1", "1.0.0.1", "8.8.8.8", "8.8.4.4", "9.9.9.9"}} {
		if _, err := ParseDNSUpstreams(bad, own); err == nil {
			t.Errorf("%v is accepted", bad)
		}
	}
	if got, err := ParseDNSUpstreams([]string{" 192.168.0.1 ", "", "192.168.0.1", "2606:4700:4700::1111"}, own); err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
}

func TestClientDNSBringsItsRoute(t *testing.T) {
	i := Interface{Address: netip.MustParsePrefix("10.8.0.1/24"), Routes: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/24")}}
	up := []netip.Addr{netip.MustParseAddr("192.168.0.1")}
	if !i.SetDNS(true, up) || !i.UsesDNS() || !i.Routed(netip.MustParseAddr("10.8.0.1")) || len(i.Routes) != 2 {
		t.Fatalf("%+v", i)
	}
	if i.SetDNS(true, up) {
		t.Fatal("nothing changes the second time")
	}
	if !i.SetDNS(false, up) || !slices.Equal(i.DNS, up) {
		t.Fatalf("%+v", i)
	}
	// Without a gateway only the tunnel and this host can be reached, however the routes are set.
	own := []netip.Addr{netip.MustParseAddr("192.168.0.15")}
	nas := netip.MustParseAddr("192.168.0.20")
	if i.Reaches(nas, own) || !i.Reaches(own[0], own) {
		t.Fatal("the LAN needs a gateway")
	}
	i.Gateway = &Gateway{}
	if !i.Reaches(nas, own) || i.Reaches(netip.MustParseAddr("172.16.0.1"), own) {
		t.Fatal("a gateway reaches what is routed")
	}
}

func TestDNSGroups(t *testing.T) {
	d := testDNS(t, NewDNSRecord{Name: "a", Address: "10.0.0.1", Group: " 家里 "}, NewDNSRecord{Name: "b", Address: "10.0.0.2"}, NewDNSRecord{Name: "c", Address: "10.0.0.3"})
	config := d.Config()
	groups := func() string {
		var out []string
		for _, r := range d.Records {
			out = append(out, r.Group)
		}
		return strings.Join(out, ",")
	}
	expect := func(want, code string, err error) {
		t.Helper()
		got := ""
		if e := AsError(err); e != nil {
			got = e.Code
		}
		if got != code || groups() != want {
			t.Fatalf("groups %q error %q, want %q %q", groups(), got, want, code)
		}
	}
	expect("家里,,", "", nil)
	expect("家里,,", "groupExists", d.AddGroup("家里", []string{"b.home.arpa"}))
	expect("家里,,", "groupEmpty", d.AddGroup("开发", nil))
	expect("家里,,", "group", d.AddGroup(" ", []string{"b.home.arpa"}))
	expect("家里,,", "notFound", d.AddGroup("开发", []string{"b.home.arpa", "x.home.arpa"}))
	expect("家里,开发,开发", "", d.AddGroup("开发", []string{"b.home.arpa", "c.home.arpa"}))
	// A new name and other records at once; what is refused changes nothing.
	expect("家里,开发,开发", "groupExists", d.ChangeGroup("开发", DNSGroupChange{Name: "家里", Names: []string{"b.home.arpa"}}))
	expect("家里,开发,开发", "groupEmpty", d.ChangeGroup("开发", DNSGroupChange{Names: []string{}}))
	expect("家里,开发,开发", "groupGone", d.ChangeGroup("", DNSGroupChange{Name: "x"}))
	expect("家里,Web/API,", "", d.ChangeGroup("开发", DNSGroupChange{Name: "Web/API", Names: []string{"b.home.arpa"}}))
	if d.Config() != config {
		t.Fatal("groups do not reach the DNS configuration")
	}
	off := false
	expect("家里,Web/API,", "", d.ChangeGroup("Web/API", DNSGroupChange{Enabled: &off}))
	if !d.Records[0].Enabled || d.Records[1].Enabled || !d.Records[2].Enabled {
		t.Fatalf("only the group is turned off: %+v", d.Records)
	}
	expect("家里,,", "", d.RemoveGroup("Web/API"))
	expect("家里,,", "groupGone", d.RemoveGroup("Web/API"))
}
