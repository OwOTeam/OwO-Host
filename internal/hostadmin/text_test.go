package hostadmin

import (
	"encoding/base64"
	"net/netip"
	"strings"
	"testing"
)

// built is a configuration that must build.
func built(s string, err error) string {
	if err != nil {
		panic(err)
	}
	return s
}

// PostUp in a wg-quick file runs as root, so no value may bring a line of its own.
func TestNoValueAddsALineToAWireGuardFile(t *testing.T) {
	const hook = "fe80::1%x\nPostUp = touch /root/pwned"
	client := ClientSettings{Addresses: []string{"10.9.0.2"}, DNS: []string{"1.1.1.1", "fe80::1", "home.lan"}, PublicKey: testServer, Endpoint: "vpn.example.com:51820", AllowedIPs: []string{"10.9.0.0/24"}}
	if err := client.Apply(&ClientTunnel{}); err != nil {
		t.Fatalf("plain addresses and search domains stay allowed: %v", err)
	}
	for code, change := range map[string]func(*ClientSettings){
		"dns":            func(s *ClientSettings) { s.DNS = []string{hook} },
		"address":        func(s *ClientSettings) { s.Addresses = []string{hook} },
		"allowedIps":     func(s *ClientSettings) { s.AllowedIPs = []string{hook} },
		"serverEndpoint": func(s *ClientSettings) { s.Endpoint = "[" + hook + "]:1" },
		"publicKey":      func(s *ClientSettings) { s.PublicKey = testServer[:20] + "\n" + testServer[20:] },
		"privateKey":     func(s *ClientSettings) { s.PrivateKey = testPrivate[:20] + "\n" + testPrivate[20:] },
		"presharedKey":   func(s *ClientSettings) { s.PresharedKey = testPSK[:20] + "\r\n" + testPSK[20:] },
	} {
		s := client
		change(&s)
		if err := s.Apply(&ClientTunnel{}); AsError(err) == nil || AsError(err).Code != code {
			t.Errorf("%s: %v", code, err)
		}
	}
	i := Interface{Name: "wg0", Address: netip.MustParsePrefix("10.8.0.1/24"), ListenPort: 1, Peers: []Peer{{Name: "phone", Address: netip.MustParseAddr("10.8.0.2")}}}
	if err := i.SetClientSettings("2001:db8::5", []string{"fd00::1"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := i.SetClientSettings(hook, nil, nil); AsError(err) == nil || AsError(err).Code != "endpoint" {
		t.Errorf("endpoint: %v", err)
	}
	if err := i.SetClientSettings("vpn.example.com", []string{hook}, nil); AsError(err) == nil || AsError(err).Code != "dns" {
		t.Errorf("dns: %v", err)
	}

	// The last check: whatever slipped into a record, the file is not built.
	i.Endpoint, i.DNS = "vpn.example.com", nil
	built(i.ServerConfig())
	built(i.ClientConfig(i.Peers[0], "priv"))
	broken := i
	broken.DNS = []netip.Addr{netip.MustParseAddr(hook)}
	if s, err := broken.ClientConfig(i.Peers[0], "priv"); AsError(err) == nil || AsError(err).Code != "lineBreak" || s != "" {
		t.Errorf("client: %v %q", err, s)
	}
	broken = i
	broken.Peers = []Peer{{Name: "a\n[Interface]\nPostUp = id"}}
	if s, err := broken.ServerConfig(); err == nil || s != "" {
		t.Errorf("server: %q", s)
	}
	if s, err := (ClientTunnel{DNS: []string{hook}}).Config(); err == nil || s != "" {
		t.Errorf("tunnel: %q", s)
	}
}

// wg refuses a key whose last letter is mistyped, and with it the whole file.
func TestKeysMustBeSpelledTheWayWgWritesThem(t *testing.T) {
	last := strings.IndexByte("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/", testServer[42])
	typo := testServer[:42] + string("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"[last+1]) + "="
	if raw, err := base64.StdEncoding.DecodeString(typo); err != nil || len(raw) != 32 {
		t.Fatal("Go's decoder takes it, which is why this needs a check")
	}
	if ValidKey(typo) || ValidKey(testServer+"\n") || !ValidKey(testServer) {
		t.Fatal("only the exact spelling")
	}
}

// wg-quick reads nothing after a "#", so adoption must not take it for part of the value.
func TestCommentsAfterAValueAreNotPartOfIt(t *testing.T) {
	c, err := ParseConfig("[Interface] # home\nAddress = 10.0.0.1/24 # server\nListenPort = 51820\nPrivateKey = " + testPrivate + " # secret\nPostUp = true # note\n\n[Peer]\n# client:phone\nPublicKey = " + testServer + " # my phone\nAllowedIPs = 10.0.0.2/32 # one\n")
	if err != nil || c.PrivateKey != testPrivate || len(c.Peers) != 1 || c.Peers[0].PublicKey != testServer || c.Peers[0].Name != "phone" || c.Extra[0] != "PostUp = true" {
		t.Fatalf("%v %+v", err, c)
	}
	if f := ParseClientFile("[Interface]\nPrivateKey = " + testPrivate + " # mine\n"); f.PrivateKey != testPrivate {
		t.Fatalf("%+v", f)
	}
}

// systemd escapes "+" and "=", so a new interface with one would never start.
func TestNewInterfaceNamesWorkInAUnitName(t *testing.T) {
	for name, want := range map[string]bool{"wg0": true, "wg-lan": true, "a.b_c": true, "a+b": false, "a=b": false, "a b": false, "": false} {
		if ValidNewInterface(name) != want {
			t.Errorf("%q", name)
		}
	}
	if !ValidInterface("a+b") {
		t.Error("an interface that has such a name can still be managed")
	}
}
