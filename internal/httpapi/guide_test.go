package httpapi

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"owohost/internal/access"
	"owohost/internal/auth"
	"owohost/internal/entry"
	"owohost/internal/guide"
	"owohost/internal/journal"
)

func TestEachAccountKeepsItsOwnTier(t *testing.T) {
	// bob is in a group that grants nothing: the guide is his own all the same.
	policy, _ := access.Open("")
	policy.Save(access.Policy{Groups: []access.Group{{Name: "guests", Users: []string{"bob"}}}})
	gate := auth.NewGate(testAccounts{}, func(a auth.Account) bool { return policy.Get().MaySignIn(a) })
	store, err := guide.Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterGuide(mux, store)
	server := httptest.NewServer(Secure(mux, gate, policy, entry.Off(), []string{"127.0.0.1"}, journal.Open("")))
	defer server.Close()
	const path = "/api/v1/guide"
	expect := func(c *http.Client, status int, contains, method, body string, header ...string) {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		for i := 0; i < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		if res.StatusCode != status || !strings.Contains(string(data), contains) {
			t.Fatalf("%s: %d %s", method, res.StatusCode, data)
		}
	}
	client := func(user string) *http.Client {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar}
		res, err := c.Post(server.URL+"/api/v1/login", "", strings.NewReader(`{"user":"`+user+`","password":"`+testPassword+`"}`))
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("login %s: %v", user, err)
		}
		res.Body.Close()
		return c
	}

	expect(http.DefaultClient, 401, "loginRequired", "GET", "")
	expect(http.DefaultClient, 401, "loginRequired", "PUT", `{"tier":"full","done":true}`)
	alice, bob := client("alice"), client("bob")
	expect(alice, 200, `"done":false`, "GET", "")
	expect(alice, 403, "", "PUT", `{"tier":"full","done":true}`, "Sec-Fetch-Site", "cross-site")
	expect(alice, 400, "invalid", "PUT", `{"tier":"root","done":true}`)
	expect(alice, 400, "invalid", "PUT", `not json`)
	expect(alice, 200, `"tier":"standard"`, "GET", "")
	expect(alice, 200, `"tier":"full"`, "PUT", `{"tier":"full","done":true}`)
	expect(bob, 200, `"tier":"basic"`, "PUT", `{"tier":"basic","done":true}`)
	expect(alice, 200, `"tier":"full"`, "GET", "")
	expect(bob, 200, `"tier":"basic"`, "GET", "")

	// Ignoring the missing VMware is each account's own, and neither it nor the level resets the other.
	expect(alice, 200, `"tier":"full"`, "PUT", `{"ignoreVmware":true}`)
	expect(alice, 200, `"ignoreVmware":true`, "PUT", `{"tier":"basic","done":true}`)
	expect(alice, 200, `"tier":"basic"`, "GET", "")
	expect(bob, 200, `"ignoreVmware":false`, "GET", "")
	expect(alice, 200, `"ignoreVmware":false`, "PUT", `{"ignoreVmware":false}`)

	// So is the notice about the interface styles, which accounts from before them still get.
	expect(alice, 200, `"lookSeen":false`, "GET", "")
	expect(alice, 200, `"lookSeen":true`, "PUT", `{"lookSeen":true}`)
	expect(alice, 200, `"lookSeen":true`, "PUT", `{"tier":"basic"}`)
	expect(bob, 200, `"lookSeen":false`, "GET", "")
}
