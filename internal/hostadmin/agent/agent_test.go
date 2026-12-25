package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// fake stands in for the system programs: it records each call and answers from tables.
type fake struct {
	mu      sync.Mutex // the firewall's timer runs programs too
	calls   []string
	inputs  []string
	answers map[string]string
	fail    map[string]string // command line → output of a failed run
	has     map[string]bool
}

func (f *fake) Run(_ context.Context, input, name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	line := strings.TrimSpace(name + " " + strings.Join(args, " "))
	f.calls = append(f.calls, line)
	f.inputs = append(f.inputs, input)
	if out, ok := f.fail[line]; ok {
		return out, errors.New("exit status 1")
	}
	return f.answers[line], nil
}

func (f *fake) Has(name string) bool { return f.has[name] }

func (f *fake) ran(prefix string) bool {
	return slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, prefix) })
}

const passwd = "root:x:0:0:root:/root:/bin/bash\nvmowner:x:1000:1000::/home/vmowner:/bin/bash\nalice:x:1001:1001::/home/alice:/bin/bash\n"
const group = "root:x:0:\nsudo:x:27:vmowner\nvmowner:x:1000:\nalice:x:1001:\ndev:x:1002:alice\n"

func newAgent(t *testing.T) (*Agent, *fake, Paths) {
	t.Helper()
	dir := t.TempDir()
	p := Paths{
		State: filepath.Join(dir, "state"), WireGuard: filepath.Join(dir, "wireguard"),
		Passwd: filepath.Join(dir, "passwd"), Group: filepath.Join(dir, "group"), Shadow: filepath.Join(dir, "shadow"),
		SSHDConfig: filepath.Join(dir, "sshd_config"), DropIn: filepath.Join(dir, "sshd_config.d", "10-owohost.conf"),
		CAPublic: filepath.Join(dir, "ca.pub"), Revoked: filepath.Join(dir, "revoked"), Home: filepath.Join(dir, "home"),
	}
	os.WriteFile(p.Passwd, []byte(passwd), 0o644)
	os.WriteFile(p.Group, []byte(group), 0o644)
	os.WriteFile(p.Shadow, []byte("alice:$y$hash:1::::::\n"), 0o600)
	os.WriteFile(p.SSHDConfig, []byte("Include /etc/ssh/sshd_config.d/*.conf\nPasswordAuthentication yes\n"), 0o644)
	f := &fake{answers: map[string]string{}, fail: map[string]string{}, has: map[string]bool{"wg": true, "wg-quick": true, "sshd": true, "apt-get": true}}
	a := New(p, f, "vmowner")
	a.Full = true
	a.Now = func() time.Time { return time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC) }
	return a, f, p
}

func call(t *testing.T, a *Agent, method, path, body string) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	var answer map[string]any
	json.Unmarshal(w.Body.Bytes(), &answer)
	return w.Code, answer
}

func TestUsersAreCreatedWithFixedArgumentsAndThePasswordOnStdin(t *testing.T) {
	a, f, _ := newAgent(t)
	code, answer := call(t, a, "POST", "/v1/accounts/users", `{"name":"bob","password":"correct horse 1","groups":["dev"]}`)
	if code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	if !f.ran("useradd --create-home --user-group --shell /bin/bash --groups dev bob") {
		t.Fatalf("%v", f.calls)
	}
	i := slices.Index(f.calls, "chpasswd")
	if i < 0 || f.inputs[i] != "bob:correct horse 1\n" {
		t.Fatalf("the password goes on standard input: %v", f.calls)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "correct horse") {
			t.Fatal("the password must never be an argument")
		}
	}
	for body, want := range map[string]string{
		`{"name":"Bob"}`:                     "name",
		`{"name":"alice"}`:                   "exists",
		`{"name":"dev"}`:                     "exists", // useradd --user-group would collide with the group
		`{"name":"bob2","password":"short"}`: "password",
		`{"name":"bob2","groups":["sudo"]}`:  "group",
		`{"name":"bob2","ssh":"maybe"}`:      "ssh",
		`{"name":"bob2","shell":"/bin/sh"}`:  "invalid",
	} {
		if _, answer := call(t, a, "POST", "/v1/accounts/users", body); answer["error"] != want {
			t.Errorf("%s: %v, want %s", body, answer, want)
		}
	}
}

func TestAFailedPasswordTakesTheNewUserAway(t *testing.T) {
	a, f, _ := newAgent(t)
	f.fail["chpasswd"] = "chpasswd: (user bob) pam_chauthtok() failed"
	if code, answer := call(t, a, "POST", "/v1/accounts/users", `{"name":"bob","password":"correct horse 1"}`); code != 502 || answer["error"] != "commandFailed" {
		t.Fatalf("%d %v", code, answer)
	}
	if !f.ran("userdel --remove bob") {
		t.Fatalf("%v", f.calls)
	}
}

func TestSystemAccountsAndThePanelUserAreOffLimits(t *testing.T) {
	a, f, _ := newAgent(t)
	for _, path := range []string{"/v1/accounts/users/root", "/v1/accounts/users/vmowner"} {
		if code, answer := call(t, a, "DELETE", path, `{}`); code != 403 || answer["error"] != "protected" {
			t.Errorf("%s: %d %v", path, code, answer)
		}
	}
	if _, answer := call(t, a, "PUT", "/v1/accounts/users/vmowner/ssh", `{"mode":"deny"}`); answer["error"] != "protected" {
		t.Fatalf("the panel's own user cannot be locked out: %v", answer)
	}
	if _, answer := call(t, a, "POST", "/v1/accounts/groups/sudo/members", `{"user":"alice","member":true}`); answer["error"] != "protected" {
		t.Fatalf("system groups are not managed: %v", answer)
	}
	if _, answer := call(t, a, "DELETE", "/v1/accounts/groups/alice", ``); answer["error"] != "primaryGroup" {
		t.Fatalf("%v", answer)
	}
	if f.ran("userdel") || f.ran("gpasswd") || f.ran("groupdel") {
		t.Fatalf("nothing may run: %v", f.calls)
	}
	if code, _ := call(t, a, "POST", "/v1/accounts/groups/dev/members", `{"user":"alice","member":false}`); code != 200 || !f.ran("gpasswd --delete alice dev") {
		t.Fatalf("%v", f.calls)
	}
	_, list := call(t, a, "GET", "/v1/accounts", "")
	users := list["users"].([]any)
	if len(users) != 2 || users[1].(map[string]any)["hasPassword"] != true || users[0].(map[string]any)["self"] != true {
		t.Fatalf("%v", users)
	}
}

func TestSSHModesAreCheckedBeforeSSHDReloads(t *testing.T) {
	a, f, p := newAgent(t)
	f.answers["sshd -T -C user=alice,host=localhost,addr=127.0.0.1"] = "passwordauthentication no\npubkeyauthentication yes\nauthenticationmethods publickey\n"
	if code, answer := call(t, a, "PUT", "/v1/accounts/users/alice/ssh", `{"mode":"key"}`); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	raw, _ := os.ReadFile(p.DropIn)
	if !strings.Contains(string(raw), "Match User alice") || !f.ran("systemctl try-reload-or-restart ssh") {
		t.Fatalf("%s %v", raw, f.calls)
	}
	good := string(raw)

	// sshd refuses the file: the previous one comes back and nothing reloads.
	f.calls = nil
	f.fail["sshd -t"] = "/etc/ssh/sshd_config.d/10-owohost.conf line 3: Bad configuration option"
	if code, answer := call(t, a, "PUT", "/v1/accounts/users/alice/ssh", `{"mode":"deny"}`); code != 502 || answer["error"] != "sshdInvalid" || !strings.Contains(answer["detail"].(string), "Bad configuration") {
		t.Fatalf("%d %v", code, answer)
	}
	if raw, _ := os.ReadFile(p.DropIn); string(raw) != good || f.ran("systemctl") {
		t.Fatalf("restored? %s %v", raw, f.calls)
	}
	delete(f.fail, "sshd -t")

	// An earlier Match in the main file wins: refused and restored.
	f.answers["sshd -T -C user=alice,host=localhost,addr=127.0.0.1"] = "passwordauthentication yes\npubkeyauthentication yes\nauthenticationmethods any\n"
	if _, answer := call(t, a, "PUT", "/v1/accounts/users/alice/ssh", `{"mode":"password"}`); answer["error"] != "overridden" {
		t.Fatalf("%v", answer)
	}
	if raw, _ := os.ReadFile(p.DropIn); string(raw) != good {
		t.Fatalf("%s", raw)
	}
	_, list := call(t, a, "GET", "/v1/accounts", "")
	if mode := list["users"].([]any)[1].(map[string]any)["ssh"]; mode != "key" {
		t.Fatalf("the record keeps the mode that is in effect: %v", mode)
	}

	os.WriteFile(p.SSHDConfig, []byte("PasswordAuthentication yes\n"), 0o644)
	if _, answer := call(t, a, "PUT", "/v1/accounts/users/alice/ssh", `{"mode":"deny"}`); answer["error"] != "includeMissing" {
		t.Fatalf("%v", answer)
	}
}

func TestCertificatesAreSignedAndThePrivateKeyNeedsThePassphrase(t *testing.T) {
	a, f, p := newAgent(t)
	if _, answer := call(t, a, "POST", "/v1/certs", `{"user":"alice","days":30,"passphrase":"a long passphrase"}`); answer["error"] != "noCA" {
		t.Fatalf("%v", answer)
	}
	if code, answer := call(t, a, "POST", "/v1/certs/ca", ``); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	drop, _ := os.ReadFile(p.DropIn)
	if !strings.Contains(string(drop), "TrustedUserCAKeys "+p.CAPublic) || !strings.Contains(string(drop), "RevokedKeys "+p.Revoked) {
		t.Fatalf("%s", drop)
	}
	if _, err := os.Stat(p.Revoked); err != nil {
		t.Fatal("sshd refuses every key when the revoked file is missing")
	}
	if info, _ := os.Stat(filepath.Join(p.State, "user_ca")); info.Mode().Perm() != 0o600 {
		t.Fatal("the CA key is root's only")
	}
	if _, answer := call(t, a, "POST", "/v1/certs/ca", ``); answer["error"] != "exists" {
		t.Fatal("one CA")
	}
	for body, want := range map[string]string{
		`{"user":"alice","days":30,"passphrase":""}`:                   "passphrase",
		`{"user":"alice","days":30,"passphrase":"short"}`:              "passphrase",
		`{"user":"alice","days":400,"passphrase":"a long passphrase"}`: "days",
		`{"user":"root","days":30,"passphrase":"a long passphrase"}`:   "protected",
	} {
		if _, answer := call(t, a, "POST", "/v1/certs", body); answer["error"] != want {
			t.Errorf("%s: %v", body, answer)
		}
	}
	code, answer := call(t, a, "POST", "/v1/certs", `{"user":"alice","days":30,"passphrase":"a long passphrase"}`)
	if code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	private := []byte(answer["privateKey"].(string))
	if _, err := ssh.ParseRawPrivateKey(private); err == nil {
		t.Fatal("the exported private key must be encrypted")
	}
	if _, err := ssh.ParseRawPrivateKeyWithPassphrase(private, []byte("a long passphrase")); err != nil {
		t.Fatal(err)
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(answer["certificate"].(string)))
	if err != nil {
		t.Fatal(err)
	}
	cert := pub.(*ssh.Certificate)
	caLine, _ := os.ReadFile(p.CAPublic)
	caKey, _, _, _, _ := ssh.ParseAuthorizedKey(caLine)
	checker := ssh.CertChecker{
		IsUserAuthority: func(k ssh.PublicKey) bool { return string(k.Marshal()) == string(caKey.Marshal()) },
		Clock:           func() time.Time { return a.Now().Add(time.Hour) },
	}
	if _, err := checker.Authenticate(connMeta("alice"), cert); err != nil {
		t.Fatalf("sshd would refuse it: %v", err)
	}
	if _, err := checker.Authenticate(connMeta("bob"), cert); err == nil {
		t.Fatal("the certificate names only alice")
	}
	if got := time.Unix(int64(cert.ValidBefore), 0).Sub(a.Now()); got != 30*24*time.Hour {
		t.Fatalf("valid for %v", got)
	}
	if f.ran("ssh-keygen") {
		t.Fatal("signing happens in the helper itself")
	}

	// Deleting the user revokes the certificate, so a later "alice" does not inherit it.
	if code, _ := call(t, a, "DELETE", "/v1/accounts/users/alice", `{"removeHome":true}`); code != 200 || !f.ran("userdel --remove alice") {
		t.Fatalf("%v", f.calls)
	}
	revoked, _ := os.ReadFile(p.Revoked)
	if !strings.Contains(string(revoked), strings.Fields(answer["publicKey"].(string))[1]) {
		t.Fatalf("%s", revoked)
	}
	_, list := call(t, a, "GET", "/v1/certs", "")
	certs := list["certs"].([]any)
	if len(certs) != 1 || certs[0].(map[string]any)["revokedAt"] == nil {
		t.Fatalf("%v", certs)
	}
	for _, c := range certs {
		if _, ok := c.(map[string]any)["privateKey"]; ok {
			t.Fatal("private keys are not kept")
		}
	}
}

type connMeta string

func (c connMeta) User() string        { return string(c) }
func (connMeta) SessionID() []byte     { return nil }
func (connMeta) ClientVersion() []byte { return nil }
func (connMeta) ServerVersion() []byte { return nil }
func (connMeta) RemoteAddr() net.Addr  { return nil }
func (connMeta) LocalAddr() net.Addr   { return nil }

func TestWireGuardInterfaceAndPeers(t *testing.T) {
	a, f, p := newAgent(t)
	body := `{"name":"wg0","address":"10.8.0.1/24","listenPort":51820,"endpoint":"vpn.example.com","dns":["1.1.1.1"],"routes":[]}`
	if code, answer := call(t, a, "POST", "/v1/wireguard/interfaces", body); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	if !f.ran("systemctl enable --now wg-quick@wg0") {
		t.Fatalf("%v", f.calls)
	}
	conf := filepath.Join(p.WireGuard, "wg0.conf")
	if info, err := os.Stat(conf); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the file holds the private key: %v", err)
	}
	if _, answer := call(t, a, "POST", "/v1/wireguard/interfaces", body); answer["error"] != "exists" {
		t.Fatalf("%v", answer)
	}
	if _, answer := call(t, a, "POST", "/v1/wireguard/interfaces", strings.Replace(body, `"wg0"`, `"wg1"`, 1)); answer["error"] != "portTaken" {
		t.Fatalf("%v", answer)
	}

	// Running: changes reach it with syncconf, not a restart.
	f.answers["systemctl is-active wg-quick@wg0"] = "active\n"
	f.answers["wg-quick strip wg0"] = "[Interface]\nPrivateKey = x\n"
	code, answer := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/peers", `{"name":"phone"}`)
	if code != 200 || answer["address"] != "10.8.0.2" || !strings.Contains(answer["config"].(string), "PrivateKey = ") {
		t.Fatalf("%d %v", code, answer)
	}
	// The file wg reads sits beside the configuration, where AppArmor lets wg read it.
	if !f.ran("wg syncconf wg0 "+filepath.Join(p.WireGuard, ".wg0.sync")) || f.ran("systemctl restart") {
		t.Fatalf("%v", f.calls)
	}
	id := answer["id"].(string)
	if _, answer := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/peers", `{"name":"phone"}`); answer["error"] != "exists" {
		t.Fatalf("%v", answer)
	}
	if _, answer := call(t, a, "POST", "/v1/wireguard/interfaces/wg0/peers", `{"name":"laptop","publicKey":"bad"}`); answer["error"] != "publicKey" {
		t.Fatalf("%v", answer)
	}
	if code, _ := call(t, a, "PUT", "/v1/wireguard/interfaces/wg0/peers/"+id, `{"disabled":true}`); code != 200 {
		t.Fatal(code)
	}
	raw, _ := os.ReadFile(conf)
	if strings.Contains(string(raw), "[Peer]") {
		t.Fatalf("a disabled user is left out of the file:\n%s", raw)
	}

	f.answers["wg show wg0 dump"] = "PRIV\tPUB\t51820\toff\n"
	_, view := call(t, a, "GET", "/v1/wireguard", "")
	list := view["interfaces"].([]any)
	wg0 := list[0].(map[string]any)
	if wg0["managed"] != true || wg0["active"] != true || len(wg0["peers"].([]any)) != 1 || wg0["peers"].([]any)[0].(map[string]any)["disabled"] != true {
		t.Fatalf("%v", wg0)
	}
	text, _ := json.Marshal(view)
	if strings.Contains(string(text), "privateKey") || strings.Contains(string(text), "presharedKey") || strings.Contains(string(text), "PRIV") {
		t.Fatalf("secrets stay in the helper: %s", text)
	}

	// An interface written by hand is listed; its service can change, its users cannot.
	os.WriteFile(filepath.Join(p.WireGuard, "office.conf"), []byte("[Interface]\n"), 0o600)
	if code, _ := call(t, a, "POST", "/v1/wireguard/interfaces/office/service", `{"action":"restart"}`); code != 200 || !f.ran("systemctl restart wg-quick@office") {
		t.Fatalf("%v", f.calls)
	}
	if _, answer := call(t, a, "POST", "/v1/wireguard/interfaces/office/peers", `{"name":"x"}`); answer["error"] != "notManaged" {
		t.Fatalf("%v", answer)
	}
	if _, answer := call(t, a, "POST", "/v1/wireguard/interfaces/office/service", `{"action":"mask"}`); answer["error"] != "invalid" {
		t.Fatalf("%v", answer)
	}

	if code, _ := call(t, a, "DELETE", "/v1/wireguard/interfaces/wg0", ""); code != 200 || !f.ran("systemctl disable --now wg-quick@wg0") {
		t.Fatalf("%v", f.calls)
	}
	if _, err := os.Stat(conf); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the file goes with the interface")
	}
}

func TestComponentsInstallWithAptOnlyWhenMissing(t *testing.T) {
	a, f, _ := newAgent(t)
	f.has["nft"], f.has["smartctl"] = true, false
	_, list := call(t, a, "GET", "/v1/components", "")
	installed := map[string]bool{}
	for _, c := range list["components"].([]any) {
		c := c.(map[string]any)
		installed[c["id"].(string)] = c["installed"].(bool)
	}
	if list["apt"] != true || !installed["wireguard"] || !installed["nftables"] || installed["smartmontools"] {
		t.Fatalf("%v", list)
	}
	if _, answer := call(t, a, "POST", "/v1/components/wireguard/install", ""); answer["result"] != "installed" || f.ran("apt-get") {
		t.Fatalf("%v", answer)
	}
	f.has["wg"] = false
	if code, _ := call(t, a, "POST", "/v1/components/wireguard/install", ""); code != 200 || !f.ran("apt-get install -y --no-install-recommends wireguard-tools iptables qrencode") {
		t.Fatalf("%v", f.calls)
	}
	if code, answer := call(t, a, "POST", "/v1/components/vmware/install", ""); code != 404 || answer["error"] != "notFound" {
		t.Fatalf("only the listed components install: %d %v", code, answer)
	}
	f.has["apt-get"] = false
	if code, answer := call(t, a, "POST", "/v1/components/smartmontools/install", ""); code != 501 || answer["error"] != "noApt" {
		t.Fatalf("%d %v", code, answer)
	}
}

func TestPeerListenerRefusesOtherUsers(t *testing.T) {
	l := &peerListener{allow: func(uid int) bool { return uid == 1000 || uid == 0 }}
	for uid, want := range map[int]bool{0: true, 1000: true, 1001: false, -1: false} {
		if l.allow(uid) != want {
			t.Errorf("uid %d", uid)
		}
	}
}

func TestPasswordsChangeForEveryOrdinaryUserOnStdin(t *testing.T) {
	a, f, p := newAgent(t)
	os.WriteFile(p.Group, []byte(strings.Replace(group, "sudo:x:27:vmowner", "sudo:x:27:", 1)), 0o644)
	os.WriteFile(p.Passwd, []byte(passwd+"john.doe:x:1003:1003::/home/john.doe:/bin/bash\n"), 0o644)
	for _, name := range []string{"alice", "vmowner", "john.doe"} { // the panel's own user too, and one useradd would refuse
		f.calls, f.inputs = nil, nil
		if code, answer := call(t, a, "PUT", "/v1/accounts/users/"+name+"/password", `{"password":"correct horse 2"}`); code != 200 {
			t.Fatalf("%s: %d %v", name, code, answer)
		}
		if len(f.calls) != 1 || f.calls[0] != "chpasswd" || f.inputs[0] != name+":correct horse 2\n" {
			t.Fatalf("%v %q", f.calls, f.inputs)
		}
	}
	f.calls = nil
	for path, want := range map[string]string{
		"/v1/accounts/users/root/password":   "protected",
		"/v1/accounts/users/nobody/password": "notFound",
	} {
		if _, answer := call(t, a, "PUT", path, `{"password":"correct horse 2"}`); answer["error"] != want {
			t.Errorf("%s: %v", path, answer)
		}
	}
	if _, answer := call(t, a, "PUT", "/v1/accounts/users/alice/password", `{"password":"short"}`); answer["error"] != "password" {
		t.Fatalf("%v", answer)
	}
	if len(f.calls) != 0 {
		t.Fatalf("nothing may run: %v", f.calls)
	}
}

func TestKeysAreWrittenAsTheUserAndMovedIntoPlace(t *testing.T) {
	a, f, _ := newAgent(t)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	key, _ := ssh.NewPublicKey(pub)
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) + " alice@laptop"
	body, _ := json.Marshal(map[string]string{"keys": "# laptop\r\n" + line + "\r\n"})
	code, answer := call(t, a, "PUT", "/v1/accounts/users/alice/keys", string(body))
	if code != 200 || len(answer["keys"].([]any)) != 1 {
		t.Fatalf("%d %v", code, answer)
	}
	file := "/home/alice/.ssh/authorized_keys"
	want := []string{
		"runuser -u alice -- test -d /home/alice",
		"runuser -u alice -- mkdir -p -m 700 /home/alice/.ssh",
		"runuser -u alice -- rm -f " + file + ".owohost-new",
		"runuser -u alice -- dd of=" + file + ".owohost-new conv=excl status=none",
		"runuser -u alice -- chmod 600 " + file + ".owohost-new",
		"runuser -u alice -- mv -f " + file + ".owohost-new " + file,
	}
	if !slices.Equal(f.calls, want) || f.inputs[3] != "# laptop\n"+line+"\n" {
		t.Fatalf("%v %q", f.calls, f.inputs)
	}

	f.calls = nil
	for body, want := range map[string]string{
		`{"keys":"ssh-ed25519 AAAA\n"}`:                     "keys",
		`{"keys":"` + line + `\nnot a key"}`:                "keys",
		`{"keys":"` + strings.Repeat(line+`\n`, 101) + `"}`: "tooManyKeys",
	} {
		if _, answer := call(t, a, "PUT", "/v1/accounts/users/alice/keys", body); answer["error"] != want {
			t.Errorf("%.40s: %v", body, answer)
		}
	}
	if _, answer := call(t, a, "PUT", "/v1/accounts/users/alice/keys", `{"keys":"`+line+`\nnot a key"}`); answer["detail"] != "2" {
		t.Errorf("the bad line is named: %v", answer)
	}
	if _, answer := call(t, a, "PUT", "/v1/accounts/users/root/keys", `{"keys":""}`); answer["error"] != "protected" {
		t.Fatalf("%v", answer)
	}
	if len(f.calls) != 0 {
		t.Fatalf("nothing may run: %v", f.calls)
	}

	// A user made without a home gets a clear refusal, and nothing else runs.
	f.calls = nil
	f.fail["runuser -u alice -- test -d /home/alice"] = ""
	if _, answer := call(t, a, "PUT", "/v1/accounts/users/alice/keys", `{"keys":""}`); answer["error"] != "noHome" || len(f.calls) != 1 {
		t.Fatalf("%v %v", answer, f.calls)
	}

	// Reading also runs as the user; a missing file is no keys.
	read := func(user string) string {
		return "runuser -u " + user + " -- dd if=/home/" + user + "/.ssh/authorized_keys iflag=nonblock,fullblock bs=65537 count=1 status=none"
	}
	f.answers[read("alice")] = line + "\n"
	f.fail[read("vmowner")] = "dd: failed to open '/home/vmowner/.ssh/authorized_keys': No such file or directory"
	_, answer = call(t, a, "GET", "/v1/accounts/users/alice/keys", "")
	if answer["text"] != line+"\n" || answer["keys"].([]any)[0].(map[string]any)["comment"] != "alice@laptop" {
		t.Fatalf("%v", answer)
	}
	_, list := call(t, a, "GET", "/v1/accounts", "")
	users := list["users"].([]any)
	if users[0].(map[string]any)["keys"] != 0.0 || users[1].(map[string]any)["keys"] != 1.0 {
		t.Fatalf("%v", users)
	}
	f.answers[read("alice")] = strings.Repeat("#", 65537)
	if _, answer := call(t, a, "GET", "/v1/accounts/users/alice/keys", ""); answer["error"] != "keysTooLarge" {
		t.Fatalf("%.80v", answer)
	}
}

func TestSMBIOSIsParsedBeforeItLeaves(t *testing.T) {
	a, _, p := newAgent(t)
	a.Paths.SMBIOS = filepath.Join(filepath.Dir(p.Passwd), "DMI")
	if code, _ := call(t, a, "GET", "/v1/smbios", ""); code != 500 {
		t.Fatalf("missing table: %d", code)
	}
	// A system record (type 1) whose serial number is string 4.
	table := []byte{1, 0x1B, 0, 0, 1, 2, 0, 4}
	table = append(table, make([]byte, 0x1B-8)...)
	table = append(table, "Dell Inc.\x00OptiPlex 7010\x00\x00SN-SECRET\x00\x00"...)
	os.WriteFile(a.Paths.SMBIOS, table, 0o400)
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/v1/smbios", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "OptiPlex 7010") || strings.Contains(w.Body.String(), "SN-SECRET") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

const issueForAlice = `{"user":"alice","days":365,"passphrase":"a long passphrase"}`

// revokedFor says whether the file sshd reads lists the certificate's key.
func revokedFor(t *testing.T, p Paths, answer map[string]any) bool {
	t.Helper()
	list, err := os.ReadFile(p.Revoked)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(list), strings.Fields(answer["publicKey"].(string))[1])
}

// The page points out certificates that open an account which became as good as root since.
func TestCertificatesFromBeforeAPromotionArePointedOut(t *testing.T) {
	a, f, p := newAgent(t)
	f.has["unix_chkpwd"] = true
	call(t, a, "POST", "/v1/certs/ca", ``)
	promoted := func() []any {
		var out []any
		_, view := call(t, a, "GET", "/v1/certs", ``)
		for _, c := range view["certs"].([]any) {
			out = append(out, c.(map[string]any)["promoted"])
		}
		return out
	}
	for range 2 {
		if code, answer := call(t, a, "POST", "/v1/certs", issueForAlice); code != 200 {
			t.Fatal(code, answer)
		}
	}
	if got := promoted(); !slices.Equal(got, []any{false, false}) {
		t.Fatal("alice is an ordinary user:", got)
	}
	os.WriteFile(p.Group, []byte(group+"docker:x:998:alice\n"), 0o644)
	if code, answer := call(t, a, "POST", "/v1/certs", strings.Replace(issueForAlice, "{", `{"current":"alice's own",`, 1)); code != 200 {
		t.Fatal(code, answer)
	}
	if got := promoted(); !slices.Equal(got, []any{false, true, true}) { // newest first
		t.Fatal(got)
	}
	call(t, a, "POST", "/v1/certs/1/revoke", ``)
	if got := promoted(); !slices.Equal(got, []any{false, true, false}) {
		t.Fatal("a revoked one opens nothing:", got)
	}
	a.Now = func() time.Time { return time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC) }
	if got := promoted(); !slices.Equal(got, []any{false, false, false}) {
		t.Fatal("nor does an expired one:", got)
	}
	// Nobody knows about records from before this was kept, so they are to be checked too.
	a.Now = func() time.Time { return time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC) }
	file := filepath.Join(p.State, "certs.json")
	data, _ := os.ReadFile(file)
	os.WriteFile(file, []byte(strings.ReplaceAll(string(data), `"privileged"`, `"unknown"`)), 0o600)
	if got := promoted(); !slices.Equal(got, []any{true, true, false}) { // the revoked one opens nothing
		t.Fatal(got)
	}
}

func TestRevokingAgainWritesWhatFailed(t *testing.T) {
	a, _, p := newAgent(t)
	call(t, a, "POST", "/v1/certs/ca", ``)
	_, first := call(t, a, "POST", "/v1/certs", issueForAlice)
	_, second := call(t, a, "POST", "/v1/certs", issueForAlice)
	a.Paths.Revoked = "/proc/none/revoked" // as on a full disk
	for _, serial := range []string{"1", "2"} {
		if code, _ := call(t, a, "POST", "/v1/certs/"+serial+"/revoke", ``); code == 200 {
			t.Fatal("the certificate still works, so this is no success")
		}
	}
	a.Paths.Revoked = p.Revoked
	if revokedFor(t, p, first) {
		t.Fatal("the premise does not hold")
	}
	_, view := call(t, a, "GET", "/v1/certs", ``)
	if view["certs"].([]any)[1].(map[string]any)["revokedAt"] != nil {
		t.Fatal("the page would hide the button to try again")
	}
	for _, serial := range []string{"1", "2"} {
		if code, answer := call(t, a, "POST", "/v1/certs/"+serial+"/revoke", ``); code != 200 {
			t.Fatal(code, answer)
		}
	}
	if !revokedFor(t, p, first) || !revokedFor(t, p, second) {
		t.Fatal("not revoked")
	}
	// The helper settles it by itself when it starts.
	os.WriteFile(p.Revoked, nil, 0o644)
	a.SettleRevoked()
	if !revokedFor(t, p, first) || !revokedFor(t, p, second) {
		t.Fatal("not settled")
	}
	// Without its records it leaves the file alone.
	os.Remove(filepath.Join(p.State, "certs.json"))
	a.SettleRevoked()
	if !revokedFor(t, p, first) {
		t.Fatal("revoked certificates work again")
	}
}

// The folder may hold public keys of someone else who had this name.
func TestNewUserDoesNotTakeOverAHomeUnasked(t *testing.T) {
	a, f, p := newAgent(t)
	os.MkdirAll(filepath.Join(p.Home, "bob", ".ssh"), 0o755)
	if code, answer := call(t, a, "POST", "/v1/accounts/users", `{"name":"bob"}`); code != 409 || answer["error"] != "homeExists" || f.ran("useradd") {
		t.Fatal(code, answer, f.calls)
	}
	if code, answer := call(t, a, "POST", "/v1/accounts/users", `{"name":"bob","keepHome":true}`); code != 200 || !f.ran("useradd") {
		t.Fatal(code, answer)
	}
	os.Symlink("/nowhere", filepath.Join(p.Home, "eve"))
	if _, answer := call(t, a, "POST", "/v1/accounts/users", `{"name":"eve"}`); answer["error"] != "homeExists" {
		t.Fatal("a link counts too:", answer)
	}
}

// Two pages open at once: the second must not bring back a key the first took away.
func TestKeysAreNotSavedOverAnothersChange(t *testing.T) {
	a, f, _ := newAgent(t)
	read := "runuser -u alice -- dd if=/home/alice/.ssh/authorized_keys iflag=nonblock,fullblock bs=65537 count=1 status=none"
	f.answers[read] = "# laptop\n"
	_, seen := call(t, a, "GET", "/v1/accounts/users/alice/keys", "")
	save := fmt.Sprintf(`{"keys":"# laptop and desk","revision":%q}`, seen["revision"])
	f.answers[read] = ""
	f.calls = nil
	if code, answer := call(t, a, "PUT", "/v1/accounts/users/alice/keys", save); code != 409 || answer["error"] != "changed" || f.ran("runuser -u alice -- mv") {
		t.Fatal(code, answer, f.calls)
	}
	f.answers[read] = "# laptop\n"
	if code, answer := call(t, a, "PUT", "/v1/accounts/users/alice/keys", save); code != 200 || !f.ran("runuser -u alice -- mv") {
		t.Fatal(code, answer)
	}
}
