package host

import (
	"net"
	"strconv"
	"testing"
)

func TestCockpitIsFoundByItsPort(t *testing.T) {
	var asked []string
	c := &Cockpit{Host: "192.168.0.15", Dial: func(a string) bool { asked = append(asked, a); return true }}
	if u := c.URL(); u != "https://192.168.0.15:9090/" {
		t.Fatal(u)
	}
	c.URL() // kept for a minute
	if len(asked) != 1 || asked[0] != "192.168.0.15:9090" {
		t.Fatalf("%v", asked)
	}
	off := &Cockpit{Host: "127.0.0.1", Dial: func(string) bool { return false }}
	if off.URL() != "" || (&Cockpit{}).URL() != "" {
		t.Fatal("nothing answers, no link")
	}
	// The real dial, against a port that listens and one that does not.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	if !dialable(l.Addr().String()) || dialable("127.0.0.1:"+strconv.Itoa(1)) {
		t.Fatal("dial")
	}
}
