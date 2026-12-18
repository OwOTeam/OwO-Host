package peer

import (
	"strings"
	"testing"
	"time"
)

// Only well-formed announcements count; this panel and paired panels are not listed; old ones expire.
func TestDiscoveryListsOnlyNewPanels(t *testing.T) {
	self := strings.Repeat("a", 64)
	s, _ := Open(Options{Dir: t.TempDir(), Name: func() string { return "t200" }, URL: "https://192.168.0.15:8780", Fingerprint: self})
	s.list = append(s.list, &Peer{ID: "p", Name: "paired", Fingerprint: strings.Repeat("c", 64)})
	d := NewDiscovery(s)
	now := time.Now()
	for _, b := range []string{
		`{"owohost":1,"name":"ubuntu","url":"https://192.168.0.5:8780","fingerprint":"` + strings.Repeat("b", 64) + `"}`,
		`{"owohost":1,"name":"me","url":"https://192.168.0.15:8780","fingerprint":"` + self + `"}`,
		`{"owohost":1,"name":"paired","url":"https://192.168.0.9:8780","fingerprint":"` + strings.Repeat("c", 64) + `"}`,
		`{"owohost":1,"name":"plain","url":"http://192.168.0.7:8780","fingerprint":"` + strings.Repeat("d", 64) + `"}`,
		`{"owohost":2,"name":"future","url":"https://192.168.0.8:8780","fingerprint":"` + strings.Repeat("e", 64) + `"}`,
		`not json`,
	} {
		d.hear([]byte(b), now)
	}
	found := d.Found(now)
	if len(found) != 1 || found[0].Name != "ubuntu" {
		t.Fatalf("%+v", found)
	}
	if len(d.Found(now.Add(2*time.Minute))) != 0 {
		t.Fatal("an announcement is forgotten after a minute")
	}
	if !s.Enabled() {
		t.Fatal("https with a fingerprint is enabled")
	}
	off, _ := Open(Options{Dir: t.TempDir(), Name: func() string { return "x" }})
	if off.Enabled() {
		t.Fatal("without an address nothing is enabled")
	}
}
