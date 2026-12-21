package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"owohost/internal/hostadmin"
)

// Keys are made when the tests run, so no key-shaped secret sits in the repository.
var (
	clientPrivate = generated(0)
	clientServer  = generated(1)
	clientFile    = "[Interface]\nPrivateKey = " + clientPrivate + "\nAddress = 10.8.0.2/32\nDNS = 192.168.0.1\n\n[Peer]\nPublicKey = " + clientServer + "\nEndpoint = vpn.example.com:51820\nAllowedIPs = 0.0.0.0/0\n"
)

// generated is a fresh key pair's private (0) or public (1) half.
func generated(half int) string {
	private, public, _ := hostadmin.GenerateKey()
	return [2]string{private, public}[half]
}

func importBody(name, config string) string {
	body, _ := json.Marshal(map[string]string{"name": name, "config": config})
	return string(body)
}

func clientsOf(t *testing.T, a *Agent) (interfaces, clients []map[string]any) {
	t.Helper()
	_, view := call(t, a, "GET", "/v1/wireguard", "")
	for _, v := range view["interfaces"].([]any) {
		interfaces = append(interfaces, v.(map[string]any))
	}
	for _, v := range view["clients"].([]any) {
		clients = append(clients, v.(map[string]any))
	}
	return interfaces, clients
}

func TestAClientTunnelIsImportedConnectedAndDeleted(t *testing.T) {
	handshakeWait, handshakePoll = 30*time.Millisecond, time.Millisecond
	a, f, p := newAgent(t)
	if code, answer := call(t, a, "POST", "/v1/wireguard/clients/import", importBody("home", strings.Replace(clientFile, "DNS", "PostUp = id; DNS", 1))); code != 400 || answer["error"] != "configKey" || answer["detail"] != "PostUp" {
		t.Fatalf("a script line is refused: %d %v", code, answer)
	}
	if code, answer := call(t, a, "POST", "/v1/wireguard/clients/import", importBody("home", clientFile)); code != 200 || answer["publicKey"] == "" {
		t.Fatalf("%d %v", code, answer)
	}
	conf := filepath.Join(p.WireGuard, "home.conf")
	if info, err := os.Stat(conf); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the file holds the private key: %v", err)
	}
	if _, answer := call(t, a, "POST", "/v1/wireguard/clients/import", importBody("home", clientFile)); answer["error"] != "exists" {
		t.Fatalf("%v", answer)
	}

	interfaces, clients := clientsOf(t, a)
	if len(interfaces) != 0 || len(clients) != 1 || clients[0]["managed"] != true || clients[0]["fullTunnel"] != true {
		t.Fatalf("a client is listed apart from the server's interfaces: %v %v", interfaces, clients)
	}
	text, _ := json.Marshal(clients)
	if strings.Contains(string(text), clientPrivate) || strings.Contains(string(text), "privateKey") {
		t.Fatalf("the private key stays in the helper: %s", text)
	}

	// A full tunnel whose server never answers is disconnected again.
	f.answers["systemctl is-active wg-quick@home"] = "active\n"
	if code, answer := call(t, a, "POST", "/v1/wireguard/clients/home/service", `{"action":"start"}`); code != 502 || answer["error"] != "noHandshake" {
		t.Fatalf("%d %v", code, answer)
	}
	if !f.ran("wg set home peer "+clientServer+" persistent-keepalive 25") || !f.ran("systemctl stop wg-quick@home") {
		t.Fatalf("%v", f.calls)
	}
	// When it cannot be taken down either, the answer says the tunnel is still up.
	f.fail["systemctl stop wg-quick@home"] = "Failed to stop"
	if _, answer := call(t, a, "POST", "/v1/wireguard/clients/home/service", `{"action":"start"}`); answer["error"] != "noHandshakeStillUp" {
		t.Fatalf("%v", answer)
	}
	delete(f.fail, "systemctl stop wg-quick@home")
	f.calls = nil
	f.answers["wg show home latest-handshakes"] = clientServer + "\t1765792800\n"
	if code, answer := call(t, a, "POST", "/v1/wireguard/clients/home/service", `{"action":"start"}`); code != 200 || f.ran("systemctl stop") || !f.ran("wg set home peer "+clientServer+" persistent-keepalive off") {
		t.Fatalf("the keepalive goes back off once it answered: %d %v %v", code, answer, f.calls)
	}

	// A change restarts a connected tunnel; the keys it leaves empty stay.
	change := `{"addresses":["10.8.0.3/32"],"dns":[],"mtu":0,"publicKey":"` + clientServer + `","endpoint":"vpn.example.com:51821","allowedIps":["10.8.0.0/24"],"keepalive":25}`
	if code, answer := call(t, a, "PUT", "/v1/wireguard/clients/home", change); code != 200 || !f.ran("systemctl restart wg-quick@home") {
		t.Fatalf("%d %v %v", code, answer, f.calls)
	}
	raw, _ := os.ReadFile(conf)
	if !strings.Contains(string(raw), "PrivateKey = "+clientPrivate) || !strings.Contains(string(raw), "Endpoint = vpn.example.com:51821") {
		t.Fatalf("%s", raw)
	}

	if code, _ := call(t, a, "DELETE", "/v1/wireguard/clients/home", ""); code != 200 || !f.ran("systemctl disable --now wg-quick@home") {
		t.Fatalf("%v", f.calls)
	}
	if _, err := os.Stat(conf); err == nil {
		t.Fatal("the file goes with the tunnel")
	}
	if _, clients := clientsOf(t, a); len(clients) != 0 {
		t.Fatalf("%v", clients)
	}
}

// A client file written by hand shows on the client side; one without scripts can be taken over.
func TestAHandWrittenClientIsTakenOverOnlyWithoutScripts(t *testing.T) {
	a, f, p := newAgent(t)
	os.MkdirAll(p.WireGuard, 0o755)
	os.WriteFile(filepath.Join(p.WireGuard, "office.conf"), []byte(clientFile), 0o600)
	os.WriteFile(filepath.Join(p.WireGuard, "vps.conf"), []byte(strings.Replace(clientFile, "DNS", "PostUp = id\nDNS", 1)), 0o600)

	interfaces, clients := clientsOf(t, a)
	if len(interfaces) != 0 || len(clients) != 2 {
		t.Fatalf("%v %v", interfaces, clients)
	}
	for _, c := range clients {
		problem, _ := c["problem"].(map[string]any)
		if c["managed"] != false || (c["name"] == "vps") != (problem != nil && problem["detail"] == "PostUp") {
			t.Fatalf("%v", c)
		}
	}
	if code, answer := call(t, a, "POST", "/v1/wireguard/clients/vps/adopt", ""); code != 400 || answer["error"] != "configKey" {
		t.Fatalf("%d %v", code, answer)
	}
	if code, _ := call(t, a, "POST", "/v1/wireguard/clients/vps/service", `{"action":"stop"}`); code != 200 || !f.ran("systemctl stop wg-quick@vps") {
		t.Fatal("its service still changes")
	}
	if code, answer := call(t, a, "POST", "/v1/wireguard/clients/office/adopt", ""); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	if _, clients := clientsOf(t, a); clients[0]["name"] != "office" || clients[0]["managed"] != true {
		t.Fatalf("%v", clients)
	}
	if code, _ := call(t, a, "POST", "/v1/wireguard/interfaces/office/peers", `{"name":"x"}`); code == 200 {
		t.Fatal("a client is not a server interface")
	}
}
