package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// signIn sets up shadow entries: alice (sudo through the group file), bob (ordinary), carol
// (locked), dave (expired), root with a password and a system user with one.
func signIn(t *testing.T) (*Agent, *fake) {
	a, f, p := newAgent(t)
	f.has["unix_chkpwd"] = true
	os.WriteFile(p.Passwd, []byte(passwd+"bob:x:1002:1002::/home/bob:/bin/bash\ncarol:x:1003:1003::/home/carol:/bin/bash\ndave:x:1004:1004::/home/dave:/bin/bash\nwww-data:x:33:33::/var/www:/usr/sbin/nologin\n"), 0o644)
	os.WriteFile(p.Group, []byte("root:x:0:\nsudo:x:27:alice\nvmowner:x:1000:\nalice:x:1001:\nbob:x:1002:\ncarol:x:1003:\ndave:x:1004:\ndev:x:1010:bob\nwww-data:x:33:\n"), 0o644)
	os.WriteFile(p.Shadow, []byte("root:$y$root:20000::::::\nalice:$y$alice:20000::::::\nbob:$6$bob:20000::::::\ncarol:!$y$carol:20000::::::\ndave:$y$dave:20000:::::20000:\nwww-data:$y$www:20000::::::\nvmowner:*:20000::::::\n"), 0o600)
	return a, f
}

func TestVerifyRunsUnixChkpwdWithThePasswordOnStdin(t *testing.T) {
	a, f := signIn(t)
	code, answer := call(t, a, "POST", "/v1/auth/verify", `{"user":"alice","password":"alice secret"}`)
	if code != 200 || answer["name"] != "alice" || answer["super"] != true {
		t.Fatalf("%d %v", code, answer)
	}
	if last := f.calls[len(f.calls)-1]; last != "unix_chkpwd alice nonull" || f.inputs[len(f.inputs)-1] != "alice secret\x00" {
		t.Fatalf("ran %q with %q", last, f.inputs[len(f.inputs)-1])
	}
	f.fail["unix_chkpwd bob nonull"] = ""
	if code, answer := call(t, a, "POST", "/v1/auth/verify", `{"user":"bob","password":"guess"}`); code != 401 || answer["error"] != "wrongPassword" {
		t.Fatalf("%d %v", code, answer)
	}
	// Locked, expired, without a password, a system account, an unknown name: all look the same,
	// and none of them reaches unix_chkpwd.
	calls := len(f.calls)
	for _, user := range []string{"carol", "dave", "vmowner", "www-data", "nobody", "../x"} {
		if code, answer := call(t, a, "POST", "/v1/auth/verify", `{"user":"`+user+`","password":"x"}`); code != 401 || answer["error"] != "wrongPassword" {
			t.Fatalf("%s: %d %v", user, code, answer)
		}
	}
	if len(f.calls) != calls {
		t.Fatalf("ran %v", f.calls[calls:])
	}
	if _, answer := call(t, a, "POST", "/v1/auth/verify", `{"user":"root","password":"r"}`); answer["super"] != true {
		t.Fatalf("root: %v", answer)
	}
	f.has["unix_chkpwd"] = false
	if code, answer := call(t, a, "POST", "/v1/auth/verify", `{"user":"alice","password":"x"}`); code != 503 || answer["error"] != "authUnavailable" {
		t.Fatalf("%d %v", code, answer)
	}
}

func TestLookupAndDirectoryListOnlyAccountsThatCanSignIn(t *testing.T) {
	a, _ := signIn(t)
	if code, answer := call(t, a, "GET", "/v1/auth/users/bob", ""); code != 200 || answer["super"] != false || len(answer["groups"].([]any)) != 2 {
		t.Fatalf("%d %v", code, answer)
	}
	if code, answer := call(t, a, "GET", "/v1/auth/users/carol", ""); code != 404 || answer["error"] != "noAccount" {
		t.Fatalf("a locked account: %d %v", code, answer)
	}
	_, answer := call(t, a, "GET", "/v1/auth/directory", "")
	var names []string
	for _, u := range answer["users"].([]any) {
		names = append(names, u.(map[string]any)["name"].(string))
	}
	if len(names) != 3 || names[0] != "root" || names[1] != "alice" || names[2] != "bob" {
		t.Fatalf("users %v", names)
	}
	groups := answer["groups"].([]any)
	if len(groups) == 0 || groups[0] != "root" {
		t.Fatalf("groups %v", groups)
	}
}

// The mark tells the panel that a password changed, and nothing about the password.
func TestTheMarkChangesWithThePassword(t *testing.T) {
	a, _ := signIn(t)
	mark := func(method, path, body string) string {
		t.Helper()
		code, answer := call(t, a, method, path, body)
		m, _ := answer["mark"].(string)
		if code != 200 || len(m) != 16 {
			t.Fatalf("%d %v", code, answer)
		}
		return m
	}
	lookup := func(user string) string { return mark("GET", "/v1/auth/users/"+user, "") }
	alice, bob := lookup("alice"), lookup("bob")
	if alice == bob || mark("POST", "/v1/auth/verify", `{"user":"alice","password":"x"}`) != alice {
		t.Fatal("not the account's own mark")
	}
	if _, answer := call(t, a, "GET", "/v1/auth/directory", ""); strings.Contains(fmt.Sprint(answer), alice) || strings.Contains(fmt.Sprint(answer), "mark") {
		t.Fatalf("in the directory: %v", answer)
	}
	shadow, _ := os.ReadFile(a.Paths.Shadow)
	os.WriteFile(a.Paths.Shadow, []byte(strings.Replace(string(shadow), "$y$alice:20000", "$y$another:20000", 1)), 0o600)
	if lookup("alice") == alice || lookup("bob") != bob {
		t.Fatal("the mark does not follow the password")
	}
}

func TestPasswordAgeAndUnusualNames(t *testing.T) {
	a, _ := signIn(t)
	today := int(a.Now().Unix() / 86400)
	verify := func(user string) int {
		code, _ := call(t, a, "POST", "/v1/auth/verify", `{"user":"`+user+`","password":"right"}`)
		return code
	}
	shadow := func(last, inactive int) string {
		return fmt.Sprintf("alice:$y$alice:%d:0:90:7:%d::\n", last, inactive)
	}
	os.WriteFile(a.Paths.Shadow, []byte(shadow(today-97, 7)), 0o600)
	if verify("alice") != 200 {
		t.Fatal("still within the inactive days")
	}
	os.WriteFile(a.Paths.Shadow, []byte(shadow(today-98, 7)), 0o600)
	if verify("alice") != 401 {
		t.Fatal("PAM refuses this account, so the panel does too")
	}
	os.WriteFile(a.Paths.Shadow, []byte(strings.Replace(shadow(today-400, 7), ":7::", ":::", 1)), 0o600)
	if verify("alice") != 200 {
		t.Fatal("without inactive days the account stays usable; the password only has to change")
	}

	// A name the directory lists signs in, also one useradd would refuse today.
	os.WriteFile(a.Paths.Passwd, []byte("john.doe:x:1005:1005::/home/john.doe:/bin/bash\n"), 0o644)
	os.WriteFile(a.Paths.Shadow, []byte("john.doe:$y$john:20000::::::\n"), 0o600)
	if verify("john.doe") != 200 {
		t.Fatal("john.doe cannot sign in")
	}
	if code, _ := call(t, a, "GET", "/v1/auth/users/john.doe", ""); code != 200 {
		t.Fatal("john.doe is not found")
	}
}

// Debian and Ubuntu have no group called wheel: one made later says nothing about sudo.
func TestOnlySystemGroupsMakeAFullAdministrator(t *testing.T) {
	a, f := signIn(t)
	super := func() any {
		_, answer := call(t, a, "GET", "/v1/auth/users/bob", "")
		return answer["super"]
	}
	groups, _ := os.ReadFile(a.Paths.Group)
	os.WriteFile(a.Paths.Group, append(groups, "wheel:x:1011:bob\n"...), 0o644)
	if super() != false {
		t.Fatal("an ordinary group called wheel made a full administrator")
	}
	if code, answer := call(t, a, "POST", "/v1/accounts/groups/wheel/members", `{"user":"alice","member":true}`); code != 403 || answer["error"] != "protected" {
		t.Fatalf("%d %v", code, answer)
	}
	_, list := call(t, a, "GET", "/v1/accounts", "")
	if s, _ := json.Marshal(list["groups"]); strings.Contains(string(s), "wheel") {
		t.Fatalf("offered for managing: %s", s)
	}
	os.WriteFile(a.Paths.Group, append(groups, "wheel:x:10:bob\n"...), 0o644)
	if super() != true {
		t.Fatal("the system's own wheel counts")
	}
	// Neither a group nor a user (whose group has the same name) of these names is made, and a new
	// user does not inherit a leftover membership.
	os.WriteFile(a.Paths.Group, []byte("sudo:x:27:gone\n"), 0o644)
	f.calls = nil
	for path, name := range map[string]string{"/v1/accounts/groups": "wheel", "/v1/accounts/users": "wheel", "/v1/accounts/users#": "gone"} {
		if code, answer := call(t, a, "POST", strings.TrimSuffix(path, "#"), `{"name":"`+name+`"}`); code != 403 || answer["error"] != "protected" {
			t.Fatalf("%s %s: %d %v", path, name, code, answer)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("ran %v", f.calls)
	}
}

// Whoever can sign in as a sudo account is root, so the helper itself asks for that account's
// password before a change that opens it, whatever the panel says.
func TestSudoAccountsChangeOnlyWithTheirOwnPassword(t *testing.T) {
	a, f := signIn(t)
	passwd, _ := os.ReadFile(a.Paths.Passwd)
	groups, _ := os.ReadFile(a.Paths.Group)
	// eve is in sudo through her primary group.
	os.WriteFile(a.Paths.Passwd, append(passwd, "eve:x:1006:27::/home/eve:/bin/bash\n"...), 0o644)
	os.WriteFile(a.Paths.Shadow, []byte("alice:$y$alice:20000::::::\neve:$y$eve:20000::::::\nbob:$y$bob:20000::::::\n"), 0o600)
	if code, answer := call(t, a, "POST", "/v1/certs/ca", ""); code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	f.fail["unix_chkpwd alice nonull"], f.fail["unix_chkpwd eve nonull"] = "", ""
	changes := func(user string) [][3]string {
		at := "/v1/accounts/users/" + user
		return [][3]string{
			{"PUT", at + "/password", `"password":"correct horse 2"`},
			{"PUT", at + "/keys", `"keys":""`},
			{"PUT", at + "/ssh", `"mode":"deny"`},
			{"POST", "/v1/certs", `"user":"` + user + `","days":1,"passphrase":"a long passphrase"`},
			{"DELETE", at, `"removeHome":false`},
		}
	}
	changed := func() bool {
		return f.ran("chpasswd") || f.ran("runuser") || f.ran("userdel") || f.ran("systemctl try-reload")
	}
	f.calls = nil
	for _, user := range []string{"alice", "eve"} {
		for i, c := range changes(user) {
			if code, answer := call(t, a, c[0], c[1], "{"+c[2]+"}"); code != 403 || answer["error"] != "sudoPassword" {
				t.Fatalf("%v without a password: %d %v", c, code, answer)
			}
			want := "sudoWrongPassword"
			if code, answer := call(t, a, c[0], c[1], "{"+c[2]+`,"current":"guess"}`); code != 403 || answer["error"] != want {
				t.Fatalf("%v with a wrong one, try %d: %d %v", c, i, code, answer)
			}
		}
	}
	if changed() {
		t.Fatalf("ran %v", f.calls)
	}
	// Five wrong ones: not even the right one is tried for a minute.
	delete(f.fail, "unix_chkpwd alice nonull")
	tries := len(f.calls)
	change := changes("alice")[0]
	if code, answer := call(t, a, change[0], change[1], "{"+change[2]+`,"current":"right"}`); code != 429 || answer["error"] != "sudoLocked" || len(f.calls) != tries {
		t.Fatalf("%d %v", code, answer)
	}
	now := a.Now()
	a.Now = func() time.Time { return now.Add(61 * time.Second) }
	for _, c := range changes("alice") {
		if code, answer := call(t, a, c[0], c[1], "{"+c[2]+`,"current":"right"}`); code != 200 {
			t.Fatalf("%v with the account's password: %d %v", c, code, answer)
		}
	}
	if i := slices.Index(f.calls, "unix_chkpwd alice nonull"); i < 0 || f.inputs[len(f.inputs)-1] == "right" {
		t.Fatalf("%v", f.calls)
	}

	// Others need none, reading keys stays open, and the list says which accounts ask.
	os.WriteFile(a.Paths.Group, groups, 0o644)
	for _, c := range changes("bob") {
		if code, answer := call(t, a, c[0], c[1], "{"+c[2]+"}"); code != 200 {
			t.Fatalf("%v: %d %v", c, code, answer)
		}
	}
	if code, _ := call(t, a, "GET", "/v1/accounts/users/alice/keys", ""); code != 200 {
		t.Fatal("public keys may be read")
	}
	_, list := call(t, a, "GET", "/v1/accounts", "")
	for _, u := range list["users"].([]any) {
		u := u.(map[string]any)
		if want := u["name"] == "alice" || u["name"] == "eve"; u["sudo"] != want {
			t.Fatalf("%v", u)
		}
	}
	// Without a password there is nothing to confirm with.
	os.WriteFile(a.Paths.Shadow, []byte("alice:!:20000::::::\n"), 0o600)
	if code, answer := call(t, a, change[0], change[1], "{"+change[2]+`,"current":"right"}`); code != 403 || answer["error"] != "sudoNoPassword" {
		t.Fatalf("%d %v", code, answer)
	}
}

// A group such as admin or docker gives root by its name, whatever its number. The panel does not
// make one or change who is in it, and an account in one changes only with its own password. None
// of this makes a full administrator of the panel.
func TestGroupsAsGoodAsRootAreOffLimits(t *testing.T) {
	names := []string{"admin", "docker", "lxd", "incus", "incus-admin", "libvirt", "libvirtd", "microk8s", "disk", "shadow", "kmem", "staff", "sudo", "wheel"}
	for _, name := range names {
		a, f := signIn(t)
		groups, _ := os.ReadFile(a.Paths.Group)
		for path, body := range map[string]string{"/v1/accounts/groups": `{"name":"` + name + `"}`, "/v1/accounts/users": `{"name":"` + name + `","password":"correct horse 1"}`} {
			os.WriteFile(a.Paths.Group, []byte("bob:x:1002:\n"), 0o644)
			if code, answer := call(t, a, "POST", path, body); code != 403 || answer["error"] != "protected" {
				t.Errorf("%s %s: %d %v", path, name, code, answer)
			}
		}
		if name == "sudo" || name == "wheel" {
			continue // see TestSudoAccountsChangeOnlyWithTheirOwnPassword
		}
		if code, answer := call(t, a, "POST", "/v1/certs/ca", ""); code != 200 {
			t.Fatalf("%d %v", code, answer)
		}
		f.calls = nil
		os.WriteFile(a.Paths.Group, append(groups, name+":x:1050:bob,gone\n"...), 0o644)
		for _, c := range [][3]string{
			{"POST", "/v1/accounts/groups/" + name + "/members", `{"user":"alice","member":true}`},
			{"POST", "/v1/accounts/groups/" + name + "/members", `{"user":"bob","member":false}`},
			{"DELETE", "/v1/accounts/groups/" + name, ""},
			{"POST", "/v1/accounts/users", `{"name":"gone"}`}, // it would inherit the leftover membership
		} {
			if code, answer := call(t, a, c[0], c[1], c[2]); code != 403 || answer["error"] != "protected" {
				t.Errorf("%s %v: %d %v", name, c, code, answer)
			}
		}
		if _, answer := call(t, a, "POST", "/v1/accounts/users", `{"name":"eve","groups":["`+name+`"]}`); answer["error"] != "group" {
			t.Errorf("a new user in %s: %v", name, answer)
		}
		at := "/v1/accounts/users/bob"
		for _, c := range [][3]string{
			{"PUT", at + "/password", `{"password":"correct horse 2"}`},
			{"PUT", at + "/keys", `{"keys":""}`},
			{"PUT", at + "/ssh", `{"mode":"deny"}`},
			{"DELETE", at, `{"removeHome":false}`},
			{"POST", "/v1/certs", `{"user":"bob","days":1,"passphrase":"a long passphrase"}`},
		} {
			if code, answer := call(t, a, c[0], c[1], c[2]); code != 403 || answer["error"] != "sudoPassword" {
				t.Errorf("%s %v: %d %v", name, c, code, answer)
			}
		}
		for _, program := range []string{"useradd", "groupadd", "groupdel", "gpasswd", "chpasswd", "userdel", "systemctl"} {
			if f.ran(program) {
				t.Fatalf("%s: ran %v", name, f.calls)
			}
		}
		if code, answer := call(t, a, "PUT", at+"/password", `{"password":"correct horse 2","current":"right"}`); code != 200 {
			t.Errorf("%s with the account's password: %d %v", name, code, answer)
		}
		if _, answer := call(t, a, "GET", "/v1/auth/users/bob", ""); answer["super"] != false {
			t.Errorf("%s made a full administrator", name)
		}
		_, list := call(t, a, "GET", "/v1/accounts", "")
		for _, u := range list["users"].([]any) {
			if u := u.(map[string]any); u["name"] == "bob" && (u["privileged"] != true || u["sudo"] != false) {
				t.Errorf("%s: %v", name, u)
			}
		}
		if s, _ := json.Marshal(list["groups"]); strings.Contains(string(s), `"`+name+`"`) {
			t.Errorf("offered for managing: %s", s)
		}
	}
}

// Wrong passwords slow the guesses at one account down and lock nobody out.
func TestWrongPasswordsSlowOneAccountDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, f := signIn(t)
		a.Now = time.Now
		f.fail["unix_chkpwd alice nonull"] = ""
		verify := func(user string) (code int, took time.Duration) {
			start := time.Now()
			code, _ = call(t, a, "POST", "/v1/auth/verify", `{"user":"`+user+`","password":"x"}`)
			return code, time.Since(start)
		}
		// The same for an account and for a name nobody has.
		for _, user := range []string{"alice", "nobody"} {
			for i := range 8 {
				code, took := verify(user)
				if want := time.Duration(max(0, min(1, i-maxGuesses+1))) * wrongPause; code != 401 || took != want {
					t.Fatalf("%s, try %d: %d after %v, want %v", user, i+1, code, took, want)
				}
			}
		}
		if code, took := verify("bob"); code != 200 || took != 0 {
			t.Fatalf("another account: %d after %v", code, took)
		}

		// Guesses sent together take turns, and hanging up does not end a turn sooner; the right
		// password gets in when it is its turn.
		start := time.Now()
		ctx, hangUp := context.WithCancel(t.Context())
		for range 2 {
			go func() {
				r := httptest.NewRequestWithContext(ctx, "POST", "/v1/auth/verify", strings.NewReader(`{"user":"alice","password":"x"}`))
				a.Handler().ServeHTTP(httptest.NewRecorder(), r)
			}()
		}
		synctest.Wait()
		hangUp()
		time.Sleep(time.Second)
		f.mu.Lock()
		delete(f.fail, "unix_chkpwd alice nonull")
		f.mu.Unlock()
		if code, _ := verify("alice"); code != 200 || time.Since(start) != wrongPause {
			t.Fatalf("the right password: %d after %v", code, time.Since(start))
		}
		// It starts over after a right one, and after a minute without any.
		f.fail["unix_chkpwd alice nonull"] = ""
		if _, took := verify("alice"); took != 0 {
			t.Fatalf("%v", took)
		}
		time.Sleep(guessPause)
		if _, took := verify("nobody"); took != 0 || len(a.wrong) != 1 {
			t.Fatalf("%v, %d names kept", took, len(a.wrong))
		}
	})
}

func TestOnlySignInWithoutAdminOn(t *testing.T) {
	a, _ := signIn(t)
	a.Full = false
	if code, _ := call(t, a, "GET", "/v1/firewall", ""); code != 404 {
		t.Fatal("the firewall is offered without admin on")
	}
	if _, answer := call(t, a, "GET", "/v1/status", ""); len(answer["features"].([]any)) != 1 {
		t.Fatalf("%v", answer)
	}
	if code, _ := call(t, a, "GET", "/v1/auth/users/bob", ""); code != 200 {
		t.Fatal("sign-in is always there")
	}
}
