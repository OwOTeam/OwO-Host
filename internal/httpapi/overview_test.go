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
	"owohost/internal/journal"
	"owohost/internal/overview"
	"owohost/internal/peer"
)

func TestEachAccountArrangesItsOwnOverview(t *testing.T) {
	// bob is in a group that grants nothing: the page is his own all the same.
	policy, _ := access.Open("")
	policy.Save(access.Policy{Groups: []access.Group{{Name: "guests", Users: []string{"bob"}}}})
	gate := auth.NewGate(testAccounts{}, func(a auth.Account) bool { return policy.Get().MaySignIn(a) })
	store, err := overview.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	peers, _ := peer.Open(peer.Options{Dir: t.TempDir()})
	RegisterOverview(mux, NewOverviewSync(store, peers, testAccounts{}), peers, journal.Open(""))
	server := httptest.NewServer(Secure(mux, gate, policy, entry.Off(), []string{"127.0.0.1"}, journal.Open("")))
	defer server.Close()
	expect := func(c *http.Client, status int, contains, method, path, body string, header ...string) {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+"/api/v1/overview"+path, strings.NewReader(body))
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
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, data)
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

	const layout, devices = `{"widgets":[{"id":"wake","size":"narrow"}]}`, `{"devices":[{"name":"NAS","mac":"AA:BB:CC:DD:EE:01"}]}`
	expect(http.DefaultClient, 401, "loginRequired", "GET", "", "")
	expect(http.DefaultClient, 401, "loginRequired", "PUT", "/layout", layout)
	expect(http.DefaultClient, 401, "loginRequired", "PUT", "/devices", devices)
	alice, bob := client("alice"), client("bob")
	expect(alice, 200, `"widgets":null`, "GET", "", "")
	expect(alice, 200, `"devices":[]`, "GET", "", "")
	expect(alice, 403, "", "PUT", "/layout", layout, "Sec-Fetch-Site", "cross-site")
	expect(alice, 403, "", "PUT", "/devices", devices, "Sec-Fetch-Site", "cross-site")
	expect(alice, 400, "invalid", "PUT", "/layout", `not json`)
	expect(alice, 400, "invalid", "PUT", "/layout", `{"widgets":[{"id":"wake","size":"huge"}]}`)
	expect(alice, 400, "invalid", "PUT", "/devices", `{"devices":[{"name":"NAS","mac":"nonsense"}]}`)
	expect(alice, 200, `[{"id":"wake","size":"narrow"}]`, "PUT", "/layout", layout)
	expect(alice, 200, `"mac":"aa:bb:cc:dd:ee:01"`, "PUT", "/devices", devices)
	expect(alice, 200, `[{"id":"wake","size":"narrow"}]`, "GET", "", "")
	expect(bob, 200, `"widgets":null`, "GET", "", "")
	expect(bob, 200, `"widgets":[]`, "PUT", "/layout", `{"widgets":[]}`)
	expect(alice, 200, `"widgets":null`, "PUT", "/layout", `{"widgets":null}`)
	expect(alice, 200, `"name":"NAS"`, "GET", "", "")

	const look = `{"theme":"dark","style":"glass","lang":"zh-CN","adapter":"eth0"}`
	expect(http.DefaultClient, 401, "loginRequired", "PUT", "/look", look)
	expect(alice, 403, "", "PUT", "/look", look, "Sec-Fetch-Site", "cross-site")
	expect(alice, 200, `"look":`+look, "PUT", "/look", look)
	expect(alice, 400, "invalid", "PUT", "/look", `{"theme":"pink","style":"glass","lang":"en"}`)

	// Syncing is for administrators, whose name means the same person on several hosts.
	for _, try := range [][2]string{{"POST", "/sync"}, {"PUT", "/sync/a1"}, {"POST", "/sync/a1"}, {"DELETE", "/sync/a1"}, {"POST", "/undo"}} {
		expect(http.DefaultClient, 401, "loginRequired", try[0], try[1], "{}")
		expect(bob, 403, "forbidden", try[0], try[1], "{}")
		expect(alice, 403, "", try[0], try[1], "{}", "Sec-Fetch-Site", "cross-site")
	}
	expect(alice, 404, "notFound", "PUT", "/sync/a1", "{}")
	expect(alice, 404, "notFound", "POST", "/sync/a1", "{}")
	expect(alice, 404, "notFound", "POST", "/sync/a1", `{"to":true}`)
	expect(alice, 400, "invalid", "PUT", "/sync/a1", `{"use":"both"}`)
}
