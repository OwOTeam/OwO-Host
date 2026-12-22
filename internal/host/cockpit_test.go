package host

import (
	"net"
	"strconv"
	"testing"
)

func TestCockpitIsFoundByItsPort(t *testing.T) {
	var asked []string
	at := func(ip string) func() string { return func() string { return ip } }
	c := &Cockpit{Host: at("192.168.0.15"), Dial: func(a string) bool { asked = append(asked, a); return true }}
	if u := c.URL(); u != "https://192.168.0.15:9090/" {
		t.Fatal(u)
	}
	c.URL() // kept for a while
	if len(asked) != 1 || asked[0] != "192.168.0.15:9090" {
		t.Fatalf("%v", asked)
	}
	off := &Cockpit{Host: at("127.0.0.1"), Dial: func(string) bool { return false }}
	if off.URL() != "" || (&Cockpit{Host: at("")}).URL() != "" {
		t.Fatal("nothing answers, no link")
	}
	// The real dial, against a port that listens and one that does not.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	if !dialable(l.Addr().String()) || dialable("127.0.0.1:"+strconv.Itoa(1)) {
		t.Fatal("dial")
	}
}
