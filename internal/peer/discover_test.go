package peer

import (
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

var lan = net.IPv4(192, 168, 0, 5)

func beacon(name, host, fingerprint string) []byte {
	data, _ := json.Marshal(Beacon{1, name, "https://" + host + ":8780", strings.Repeat(fingerprint, 64)})
	return data
}

func names(found []Found) (list []string) {
	for _, f := range found {
		list = append(list, f.Name)
	}
	return list
}

func TestAnnouncementsComeFromTheLAN(t *testing.T) {
	d := NewDiscovery(newStore(t, t.TempDir()))
	now := time.Now()
	for _, from := range []string{"203.0.113.9", "8.8.8.8", "0.0.0.0", "127.0.0.1"} {
		d.hear(beacon("x", "192.168.0.5", "a"), net.ParseIP(from), now)
	}
	if got := d.Found(now); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	for _, from := range []string{"10.1.2.3", "172.16.0.9", "192.168.0.5"} {
		d.hear(beacon(from, from, "a"), net.ParseIP(from), now)
	}
	if got := d.Found(now); len(got) != 3 {
		t.Fatalf("%+v", got)
	}
}

// However many announcements arrive, a panel that announces itself now is listed.
func TestAFullListMakesRoom(t *testing.T) {
	d := NewDiscovery(newStore(t, t.TempDir()))
	now := time.Now()
	for i := range 200 { // one sender
		d.hear(beacon(fmt.Sprint("fake", i), fmt.Sprint("192.168.7.", i), "a"), lan, now.Add(time.Duration(i)*time.Millisecond))
	}
	if got := d.Found(now); len(got) != perHost {
		t.Fatalf("one sender takes %d places", len(got))
	}
	for i := range 200 { // many senders
		d.hear(beacon(fmt.Sprint("fake", i), fmt.Sprint("192.168.7.", i), "a"), net.IPv4(192, 168, 7, byte(i)), now.Add(time.Duration(200+i)*time.Millisecond))
	}
	now = now.Add(time.Second)
	d.hear(beacon("real", "192.168.0.9", "b"), net.IPv4(192, 168, 0, 9), now)
	if got := names(d.Found(now)); len(got) != maxFound || !slices.Contains(got, "real") {
		t.Fatal(got)
	}
	// Someone else claims its address: both are listed, with their own fingerprints.
	d.hear(beacon("real", "192.168.0.9", "c"), net.IPv4(192, 168, 7, 1), now)
	claims := 0
	for _, f := range d.Found(now) {
		if f.URL == "https://192.168.0.9:8780" {
			claims++
		}
	}
	if claims != 2 {
		t.Fatalf("%d entries for the address", claims)
	}
}

// Only well-formed announcements count; this panel and paired panels are not listed; old ones expire.
func TestDiscoveryListsOnlyNewPanels(t *testing.T) {
	self := strings.Repeat("a", 64)
	s, _ := Open(Options{Dir: t.TempDir(), Name: func() string { return "t200" }, Self: func() (string, string) { return "https://192.168.0.15:8780", self }})
	s.list = append(s.list, &Peer{ID: "p", Name: "paired", Fingerprint: strings.Repeat("c", 64)})
	d := NewDiscovery(s)
	now := time.Now()
	for _, b := range []string{
		`{"owohost":1,"name":"ubuntu","url":"https://192.168.0.5:8780","fingerprint":"` + strings.Repeat("b", 64) + `"}`,
		`{"owohost":1,"name":"me","url":"https://192.168.0.15:8780","fingerprint":"` + self + `"}`,
		`{"owohost":1,"name":"paired","url":"https://192.168.0.9:8780","fingerprint":"` + strings.Repeat("c", 64) + `"}`,
		`{"owohost":1,"name":"plain","url":"http://192.168.0.7:8780","fingerprint":"` + strings.Repeat("d", 64) + `"}`,
		`{"owohost":2,"name":"future","url":"https://192.168.0.8:8780","fingerprint":"` + strings.Repeat("e", 64) + `"}`,
		`{"owohost":1,"name":"outside","url":"https://203.0.113.5:8780","fingerprint":"` + strings.Repeat("f", 64) + `"}`,
		`{"owohost":1,"name":"named","url":"https://panel.example:8780","fingerprint":"` + strings.Repeat("f", 64) + `"}`,
		`{"owohost":1,"name":"longer","url":"https://192.168.0.6:8780/elsewhere","fingerprint":"` + strings.Repeat("f", 64) + `"}`,
		`{"owohost":1,"name":"local","url":"https://127.0.0.1:8780","fingerprint":"` + strings.Repeat("f", 64) + `"}`,
		`not json`,
	} {
		d.hear([]byte(b), lan, now)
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
	off := newStore(t, t.TempDir())
	if off.Enabled() {
		t.Fatal("without an address nothing is enabled")
	}
}
