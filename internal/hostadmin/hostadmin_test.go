package hostadmin

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
)

func TestNamesAndSecrets(t *testing.T) {
	for name, want := range map[string]bool{"alice": true, "_svc": true, "a-b_1": true, "Alice": false, "1abc": false, "": false, "a b": false, strings.Repeat("a", 33): false, "root;id": false} {
		if ValidAccount(name) != want {
			t.Errorf("account %q", name)
		}
	}
	for name, want := range map[string]bool{"wg0": true, "home-vpn": true, "a=b+c.d": true, "": false, "toolonginterface": false, "wg/0": false, "../x": false} {
		if ValidInterface(name) != want {
			t.Errorf("interface %q", name)
		}
	}
	for s, want := range map[string]bool{"0123456789": true, "pass:word!12": true, "short": false, "with\nnewline12": false, strings.Repeat("x", 129): false} {
		if ValidSecret(s) != want {
			t.Errorf("secret %q", s)
		}
	}
	if !Ordinary(1000) || Ordinary(999) || Ordinary(0) || Ordinary(65534) {
		t.Fatal("ordinary range")
	}
}

func TestNewInterfaceChecks(t *testing.T) {
	good := NewInterface{Name: "wg0", Address: "10.8.0.1/24", ListenPort: 51820, Endpoint: "vpn.example.com"}
	i, err := good.Check(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(i.Routes) != 1 || i.Routes[0].String() != "10.8.0.0/24" {
		t.Fatalf("routes default to the network: %v", i.Routes)
	}
	cases := map[string]func(*NewInterface){
		"name":      func(n *NewInterface) { n.Name = "wg 0" },
		"address":   func(n *NewInterface) { n.Address = "10.8.0.0/24" },
		"broadcast": func(n *NewInterface) { n.Address = "10.8.0.255/24" },
		"v6":        func(n *NewInterface) { n.Address = "fd00::1/64" },
		"/31":       func(n *NewInterface) { n.Address = "10.8.0.1/31" },
		"port":      func(n *NewInterface) { n.ListenPort = 0 },
		"endpoint":  func(n *NewInterface) { n.Endpoint = "bad host/x" },
		"dns":       func(n *NewInterface) { n.DNS = []string{"one.one"} },
		"route":     func(n *NewInterface) { n.Routes = []string{"10.0.0.1/8"} },
	}
	for label, change := range cases {
		n := good
		change(&n)
		if _, err := n.Check(nil); err == nil {
			t.Errorf("%s accepted", label)
		}
	}
	if _, err := good.Check([]int{51820}); AsError(err) == nil || AsError(err).Code != "portTaken" {
		t.Fatalf("%v", err)
	}
}

func TestAddressesAndConfigs(t *testing.T) {
	i, _ := NewInterface{Name: "wg0", Address: "10.8.0.1/29", ListenPort: 51820, Endpoint: "203.0.113.5", DNS: []string{"1.1.1.1"}, Routes: []string{"0.0.0.0/0"}}.Check(nil)
	i.PrivateKey, i.PublicKey, _ = GenerateKey()
	for n := 2; n <= 6; n++ {
		a, err := i.NextAddress()
		if err != nil || a != netip.AddrFrom4([4]byte{10, 8, 0, byte(n)}) {
			t.Fatalf("%d: %v %v", n, a, err)
		}
		i.Peers = append(i.Peers, Peer{Name: "p", Address: a, PublicKey: "k", PresharedKey: "s", Disabled: n == 3})
	}
	if _, err := i.NextAddress(); AsError(err) == nil || AsError(err).Code != "networkFull" {
		t.Fatalf("the /29 has five host addresses: %v", err)
	}
	if i.AddressFree(netip.MustParseAddr("10.8.0.1")) || i.AddressFree(netip.MustParseAddr("10.8.0.7")) || i.AddressFree(netip.MustParseAddr("10.9.0.1")) {
		t.Fatal("server, broadcast and outside addresses are not free")
	}
	server := built(i.ServerConfig())
	if strings.Count(server, "[Peer]") != 4 || strings.Contains(server, "10.8.0.3/32") {
		t.Fatalf("a disabled peer stays out of the file:\n%s", server)
	}
	priv, pub, err := GenerateKey()
	if err != nil || !ValidKey(priv) || !ValidKey(pub) || priv == pub || !ValidKey(GeneratePresharedKey()) {
		t.Fatal("keys")
	}
	client := built(i.ClientConfig(i.Peers[0], priv))
	for _, want := range []string{"PrivateKey = " + priv, "Address = 10.8.0.2/32", "DNS = 1.1.1.1", "PublicKey = " + i.PublicKey, "Endpoint = 203.0.113.5:51820", "AllowedIPs = 0.0.0.0/0"} {
		if !strings.Contains(client, want) {
			t.Errorf("client config lacks %q:\n%s", want, client)
		}
	}
}

func TestParseDumpSkipsTheInterfaceLine(t *testing.T) {
	dump := "PRIVATE\tPUBLIC\t51820\toff\n" +
		"peerA\tPSK\t198.51.100.7:4000\t10.8.0.2/32\t1765800000\t1024\t2048\t25\n" +
		"peerB\t(none)\t(none)\t10.8.0.3/32\t0\t0\t0\toff\n"
	peers := ParseDump(dump)
	if len(peers) != 2 || peers[0].PublicKey != "peerA" || peers[0].Received != 1024 || peers[0].Sent != 2048 || peers[0].LastHandshake == nil || peers[0].AllowedIPs != "10.8.0.2/32" {
		t.Fatalf("%+v", peers)
	}
	if peers[1].Endpoint != "" || peers[1].LastHandshake != nil {
		t.Fatalf("%+v", peers[1])
	}
	for _, p := range peers {
		if p.PublicKey == "PRIVATE" || p.PublicKey == "PSK" {
			t.Fatal("secrets leaked")
		}
	}
}

func TestSSHDropIn(t *testing.T) {
	text := SSHPolicy{Users: map[string]string{"bob": SSHDeny, "alice": SSHKey, "carol": SSHBoth, "dave": SSHAny}, CA: "/etc/ssh/ca.pub", Revoked: "/etc/ssh/revoked"}.SSHDropIn()
	for _, want := range []string{
		"TrustedUserCAKeys /etc/ssh/ca.pub\nRevokedKeys /etc/ssh/revoked\n",
		"DenyUsers bob\n",
		"Match User alice\n\tPasswordAuthentication no\n\tKbdInteractiveAuthentication no\n\tPubkeyAuthentication yes\n\tAuthenticationMethods publickey\n",
		"Match User carol\n\tPasswordAuthentication yes\n\tKbdInteractiveAuthentication no\n\tPubkeyAuthentication yes\n\tAuthenticationMethods publickey,password\n",
		"AuthenticationMethods publickey password\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if !strings.HasSuffix(text, "\nMatch all\n") {
		t.Fatalf("the last block must be closed:\n%s", text)
	}
	if strings.Index(text, "DenyUsers") > strings.Index(text, "Match") {
		t.Fatal("DenyUsers is global and must come before any Match")
	}
	if strings.Contains(SSHPolicy{}.SSHDropIn(), "Match") {
		t.Fatal("no users, no blocks")
	}
}

func TestSSHEffective(t *testing.T) {
	out := "port 22\npasswordauthentication no\npubkeyauthentication yes\nauthenticationmethods publickey\n"
	if !SSHEffective(SSHKey, out) || SSHEffective(SSHPassword, out) || SSHEffective(SSHBoth, out) {
		t.Fatal("effective check")
	}
	if !SSHEffective(SSHDeny, "") || !SSHEffective(SSHSystem, "") {
		t.Fatal("modes without a block need no check")
	}
}

func TestIncludesAndAccountFiles(t *testing.T) {
	if !IncludesDropIns("# x\nInclude /etc/ssh/sshd_config.d/*.conf\nPort 22\n") || IncludesDropIns("Port 22\n#Include /etc/ssh/sshd_config.d/*.conf\n") {
		t.Fatal("include detection")
	}
	users := ParsePasswd("root:x:0:0:root:/root:/bin/bash\nalice:x:1000:1000:,,,:/home/alice:/bin/bash\nbroken\n")
	if len(users) != 2 || users[1].Name != "alice" || users[1].UID != 1000 || users[1].Home != "/home/alice" {
		t.Fatalf("%+v", users)
	}
	groups := ParseGroup("sudo:x:27:alice\ndev:x:1001:alice,bob\nempty:x:1002:\n")
	if len(groups) != 3 || len(groups[1].Members) != 2 || len(groups[2].Members) != 0 {
		t.Fatalf("%+v", groups)
	}
	set := WithPassword("alice:$y$abc:1::::::\nbob:!:1::::::\ncarol:*:1::::::\ndan::1::::::\neve:!$y$locked:1::::::\n")
	if !set["alice"] || set["bob"] || set["carol"] || set["dan"] || set["eve"] {
		t.Fatalf("%v", set)
	}
}

// An interface may have an IPv6 network beside its IPv4 one: each user gets one address of each,
// and both reach the server and client files.
func TestDualStackAddresses(t *testing.T) {
	for _, bad := range []string{"fe80::1/64", "fd42::/64", "fd42::1/40", "fd42::1/124", "10.0.0.1/24", "ff02::1/64", "::ffff:10.0.0.1/120"} {
		if _, err := ParseAddress6(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	i, err := NewInterface{Name: "wg0", Address: "10.8.0.1/24", Address6: "fd42:8::1/64", ListenPort: 51820, Endpoint: "2001:db8::5"}.Check(nil)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(i.Routes) != "[10.8.0.0/24 fd42:8::/64]" {
		t.Fatal(i.Routes)
	}
	a, _ := i.NextAddress()
	a6, err := i.NextAddress6()
	if err != nil || a6.String() != "fd42:8::2" {
		t.Fatal(a6, err)
	}
	i.Peers = append(i.Peers, Peer{Name: "phone", PublicKey: "k", Address: a, Address6: a6})
	if next, _ := i.NextAddress6(); next.String() != "fd42:8::3" || i.AddressFree6(a6) || !i.AddressFree6(netip.MustParseAddr("fd42:8::99")) || i.AddressFree6(netip.MustParseAddr("fd43::5")) {
		t.Fatal("IPv6 addresses are handed out once, inside the network")
	}
	server, client := built(i.ServerConfig()), built(i.ClientConfig(i.Peers[0], "priv"))
	for _, want := range []string{"Address = 10.8.0.1/24, fd42:8::1/64", "AllowedIPs = 10.8.0.2/32, fd42:8::2/128"} {
		if !strings.Contains(server, want) {
			t.Errorf("server lacks %q:\n%s", want, server)
		}
	}
	for _, want := range []string{"Address = 10.8.0.2/32, fd42:8::2/128", "Endpoint = [2001:db8::5]:51820", "AllowedIPs = 10.8.0.0/24, fd42:8::/64"} {
		if !strings.Contains(client, want) {
			t.Errorf("client lacks %q:\n%s", want, client)
		}
	}
	// A new IPv6 network renumbers everyone; none takes it away.
	if err := i.SetAddress6(netip.MustParsePrefix("fd99::1/64")); err != nil || i.Peers[0].Address6.String() != "fd99::2" {
		t.Fatal(i.Peers[0].Address6, err)
	}
	i.SetAddress6(netip.Prefix{})
	if i.Peers[0].Address6.IsValid() || strings.Contains(built(i.ServerConfig()), "fd99") {
		t.Fatal(built(i.ServerConfig()))
	}
}
