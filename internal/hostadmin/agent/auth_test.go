package agent

import (
	"os"
	"testing"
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
