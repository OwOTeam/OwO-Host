package ddns

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const token = "test-token-0123456789"

// fakeDNS is a provider in memory.
type fakeDNS struct {
	records []Record
	writes  int
	err     error
	finding func() // runs while a check waits for the provider
}

func (f *fakeDNS) Zones(_ context.Context, t string) ([]Zone, error) {
	if t != token {
		return nil, fail(CodeTokenRejected)
	}
	return []Zone{{"z1", "example.com"}}, f.err
}
func (f *fakeDNS) List(_ context.Context, _, _ string) ([]Record, error) {
	return f.records, f.err
}
func (f *fakeDNS) Find(_ context.Context, _, _, kind, name string) ([]Record, error) {
	if f.finding != nil {
		f.finding()
	}
	var out []Record
	for _, r := range f.records {
		if r.Type == kind && r.Name == name {
			out = append(out, r)
		}
	}
	return out, f.err
}
func (f *fakeDNS) Create(_ context.Context, _, _ string, r Record) error {
	f.writes++
	r.ID = "new"
	f.records = append(f.records, r)
	return f.err
}
func (f *fakeDNS) Update(_ context.Context, _, _ string, r Record, proxied *bool) error {
	f.writes++
	for i := range f.records {
		if f.records[i].ID == r.ID {
			f.records[i].Content = r.Content
			if proxied != nil {
				f.records[i].Proxied = *proxied
			}
		}
	}
	return f.err
}

type fixture struct {
	*Service
	dns     *fakeDNS
	ip      string // "" when the public address cannot be found
	changes []Change
}

func start(t *testing.T, dir string, dns *fakeDNS) *fixture {
	t.Helper()
	f := &fixture{dns: dns, ip: "203.0.113.7"}
	s, err := Open(Options{Dir: dir, Provider: dns, Report: func(c Change) { f.changes = append(f.changes, c) },
		PublicIP: func(context.Context, bool) (netip.Addr, error) {
			if f.ip == "" {
				return netip.Addr{}, fail(CodeNoPublicIP)
			}
			return netip.MustParseAddr(f.ip), nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	f.Service = s
	return f
}

func code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestRecordFollowsTheAddress(t *testing.T) {
	dir := t.TempDir()
	f := start(t, dir, &fakeDNS{})
	if err := f.SetToken(t.Context(), " "+token+"​\n"); err != nil {
		t.Fatal(err)
	}
	b, err := f.Add(t.Context(), NewBinding{ZoneID: "z1", Name: "home", Type: "A"})
	if err != nil || b.Name != "home.example.com" || f.dns.records[0].Content != "203.0.113.7" {
		t.Fatalf("%+v %v", b, err)
	}
	// Nothing changed: no write, nothing in the journal.
	if !f.Check(t.Context()) || f.dns.writes != 1 || len(f.changes) != 0 {
		t.Fatalf("%d writes, %+v", f.dns.writes, f.changes)
	}
	f.ip = "203.0.113.8"
	if !f.Check(t.Context()) || f.dns.records[0].Content != "203.0.113.8" || len(f.changes) != 1 || f.changes[0].From != "203.0.113.7" {
		t.Fatalf("%+v %+v", f.dns.records, f.changes)
	}
	// Someone changed the record elsewhere: noticed although the address is the same.
	f.dns.records[0].Content = "198.51.100.1"
	if f.Check(t.Context()); f.dns.records[0].Content != "203.0.113.8" || f.changes[1].From != "198.51.100.1" {
		t.Fatalf("%+v", f.dns.records)
	}
	// The settings survive a restart, and a deleted record is made again.
	f.dns.records = nil
	again := start(t, dir, f.dns)
	again.ip = f.ip
	if v := again.View(); !v.TokenSet || len(v.Records) != 1 || v.Records[0].IP != "203.0.113.8" || v.Records[0].UpdatedAt.IsZero() {
		t.Fatalf("%+v", v)
	}
	if !again.Check(t.Context()) || len(f.dns.records) != 1 {
		t.Fatal("the record should be back")
	}
}

// Whoever turns a record off wants to point it elsewhere: a check that is under way must not put this
// host's address back.
func TestACheckUnderWayStopsWithItsRecord(t *testing.T) {
	for name, stop := range map[string]func(*fixture, string) error{
		"off":     func(f *fixture, id string) error { _, err := f.Enable(id, false); return err },
		"removed": func(f *fixture, id string) error { _, err := f.Remove(id); return err },
		"token":   func(f *fixture, _ string) error { return f.ForgetToken() },
		"still on": func(f *fixture, id string) error {
			_, err := f.Enable(id, true)
			return err
		},
	} {
		f := start(t, t.TempDir(), &fakeDNS{})
		f.SetToken(t.Context(), token)
		b, err := f.Add(t.Context(), NewBinding{ZoneID: "z1", Name: "home", Type: "A"})
		if err != nil {
			t.Fatal(err)
		}
		f.dns.records[0].Content = "198.51.100.1"
		f.dns.finding = func() {
			if err := stop(f, b.ID); err != nil {
				t.Fatal(name, err)
			}
		}
		want := 1
		if name == "still on" {
			want = 2
		}
		if ok := f.Check(t.Context()); !ok || f.dns.writes != want || len(f.changes) != want-1 {
			t.Errorf("%s: %v, %d writes, %+v", name, ok, f.dns.writes, f.changes)
		}
	}
}

func TestFailuresAreReportedOnce(t *testing.T) {
	f := start(t, t.TempDir(), &fakeDNS{})
	f.SetToken(t.Context(), token)
	f.Add(t.Context(), NewBinding{ZoneID: "z1", Name: "@", Type: "A"})
	writes := f.dns.writes
	f.ip = ""
	for range 3 {
		if f.Check(t.Context()) {
			t.Fatal("a check without an address is a failure")
		}
	}
	if len(f.changes) != 1 || f.changes[0].Code != CodeNoPublicIP || f.dns.writes != writes {
		t.Fatalf("%+v", f.changes)
	}
	f.ip, f.dns.err = "203.0.113.9", &Error{CodeNoPermission, "Authentication error (10000)"}
	f.Check(t.Context())
	if r := f.View().Records[0]; r.Code != CodeNoPermission || r.Detail == "" || len(f.changes) != 2 {
		t.Fatalf("%+v", r)
	}
	f.dns.err = nil
	if !f.Check(t.Context()) || f.View().Records[0].Code != "" || f.dns.records[0].Content != "203.0.113.9" {
		t.Fatalf("%+v", f.View())
	}
}

func TestAddDoesNotTakeOverSilently(t *testing.T) {
	dns := &fakeDNS{records: []Record{{"r1", "A", "www.example.com", "198.51.100.1", true}, {"r2", "A", "two.example.com", "1.1.1.1", false}, {"r3", "A", "two.example.com", "1.0.0.1", false}}}
	f := start(t, t.TempDir(), dns)
	if _, err := f.Add(t.Context(), NewBinding{ZoneID: "z1", Name: "www", Type: "A"}); code(err) != CodeNoToken {
		t.Fatal(err)
	}
	f.SetToken(t.Context(), token)
	_, err := f.Add(t.Context(), NewBinding{ZoneID: "z1", Name: "www", Type: "A"})
	if code(err) != CodeRecordExists || AsError(err).Detail != "198.51.100.1" || dns.writes != 0 {
		t.Fatal(err)
	}
	if _, err := f.Add(t.Context(), NewBinding{ZoneID: "z1", Name: "two", Type: "A", Overwrite: true}); code(err) != CodeMultiple {
		t.Fatal(err)
	}
	if _, err := f.Add(t.Context(), NewBinding{ZoneID: "elsewhere", Name: "www", Type: "A"}); code(err) != CodeZone {
		t.Fatal(err)
	}
	b, err := f.Add(t.Context(), NewBinding{ZoneID: "z1", Name: "www", Type: "A", Overwrite: true})
	if err != nil || dns.records[0].Content != "203.0.113.7" || dns.records[0].Proxied {
		t.Fatalf("%+v %v", dns.records[0], err)
	}
	if _, err := f.Add(t.Context(), NewBinding{ZoneID: "z1", Name: "WWW.example.com", Type: "A"}); code(err) != CodeDuplicate {
		t.Fatal(err)
	}
	// Paused and removed records are left alone.
	f.Enable(b.ID, false)
	f.ip = "203.0.113.20"
	if f.Check(t.Context()); dns.records[0].Content != "203.0.113.7" {
		t.Fatal("a paused record must not change")
	}
	if _, err := f.Remove(b.ID); err != nil || len(dns.records) != 3 || len(f.View().Records) != 0 {
		t.Fatal("removing must leave the record at the provider")
	}
}

func TestTokenIsTriedAndNotShown(t *testing.T) {
	dir := t.TempDir()
	f := start(t, dir, &fakeDNS{})
	for raw, want := range map[string]string{"": CodeTokenFormat, "short": CodeTokenFormat, token + "é": CodeTokenFormat, "another-token-0123456789": CodeTokenRejected} {
		if err := f.SetToken(t.Context(), raw); code(err) != want {
			t.Errorf("%q: %v", raw, err)
		}
	}
	if f.View().TokenSet {
		t.Fatal("a refused token must not be kept")
	}
	f.SetToken(t.Context(), token)
	info, err := os.Stat(filepath.Join(dir, "ddns.json"))
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
		t.Fatalf("%v %v", info, err)
	}
	if err := f.ForgetToken(); err != nil || f.View().TokenSet {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "ddns.json")); strings.Contains(string(data), "token") {
		t.Fatalf("the token must be gone from disk: %s", data)
	}
}

func TestFullName(t *testing.T) {
	for in, want := range map[string]string{
		"": "example.com", "@": "example.com", "Home ": "home.example.com", "a.b": "a.b.example.com",
		"home.example.com": "home.example.com", "*.lab": "*.lab.example.com", "_srv": "_srv.example.com",
		"-x": "", "a..b": "", "a/b": "", "a.*": "", "中文": "", strings.Repeat("a", 64): "",
	} {
		got, err := fullName(in, "example.com")
		if got != want || (want == "") != (code(err) == CodeName) {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
}

func TestPublicAddressSources(t *testing.T) {
	for answer, want := range map[string]bool{
		"fl=1\nip=203.0.113.7\nts=1\n": true, "203.0.113.7\n": true,
		"192.168.0.4": false, "100.64.1.1": false, "2001:db8::1": false, "<html>": false,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(answer)) }))
		ip, err := publicIP(t.Context(), false, []string{"http://127.0.0.1:1", server.URL}) // the first is down
		server.Close()
		if (err == nil) != want || (want && ip.String() != "203.0.113.7") {
			t.Errorf("%q: %v %v", answer, ip, err)
		}
	}
}

func TestZoneRecordsSortedAndGuarded(t *testing.T) {
	f := start(t, t.TempDir(), &fakeDNS{records: []Record{
		{ID: "r2", Type: "AAAA", Name: "www.example.com", Content: "2001:db8::1"},
		{ID: "r1", Type: "A", Name: "api.example.com", Content: "203.0.113.5"},
	}})
	if _, err := f.ZoneRecords(t.Context(), "z1"); code(err) != CodeNoToken {
		t.Fatalf("expected noToken, got %v", err)
	}
	if err := f.SetToken(t.Context(), token); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ZoneRecords(t.Context(), ""); code(err) != CodeZone {
		t.Fatalf("expected zone error, got %v", err)
	}
	got, err := f.ZoneRecords(t.Context(), "z1")
	if err != nil || len(got) != 2 || got[0].Name != "api.example.com" || got[1].Name != "www.example.com" {
		t.Fatalf("%+v %v", got, err)
	}
}
