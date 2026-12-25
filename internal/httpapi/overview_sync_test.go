package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"owohost/internal/auth"
)

// someAccounts are the accounts of one panel's host, which may lack alice.
type someAccounts struct{ p *panel }

func (someAccounts) Verify(ctx context.Context, name, password string) (auth.Account, error) {
	return testAccounts{}.Verify(ctx, name, password)
}
func (s someAccounts) Lookup(ctx context.Context, name string) (auth.Account, error) {
	if s.p.gone.Load() {
		return auth.Account{}, auth.ErrNoAccount
	}
	return testAccounts{}.Lookup(ctx, name)
}

func TestPairedPanelsKeepAnOverviewTheSame(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	pairPanels(t, a, b)
	toB, toA := "/api/v1/overview/sync/"+onlyPeer(t, a).ID, "/api/v1/overview/sync/"+onlyPeer(t, b).ID
	const page, layout = "/api/v1/overview", "/api/v1/overview/layout"
	const wake, storage, peers = `"widgets":[{"id":"wake","size":"half"}]`, `"widgets":[{"id":"storage","size":"full"}]`, `"widgets":[{"id":"peers","size":"half"}]`

	a.do(t, 200, `"auto":false`, "GET", page, "")
	a.do(t, 200, wake, "PUT", layout, "{"+wake+"}")
	b.do(t, 200, storage, "PUT", layout, "{"+storage+"}")

	// A host without the administrator refuses, and nothing is switched on or copied.
	b.gone.Store(true)
	a.do(t, 409, "noAccount", "PUT", toB, `{}`)
	a.do(t, 409, "noAccount", "POST", toB, `{"to":true}`)
	a.do(t, 409, "noAccount", "POST", toB, `{}`)
	b.gone.Store(false)
	a.do(t, 200, wake, "GET", page, "")
	b.do(t, 200, storage, "GET", page, "")

	// Two different pages: the panel asks which one stays. Switching it on here is enough for both.
	a.do(t, 409, `"error":"differs"`, "PUT", toB, `{}`)
	b.do(t, 200, storage, "GET", page, "")
	a.do(t, 200, `"auto":true`, "PUT", toB, `{"use":"mine"}`)
	b.do(t, 200, wake, "GET", page, "")
	b.do(t, 200, `"auto":true`, "GET", page, "")
	b.do(t, 200, `"previous":{"at"`, "GET", page, "")

	// A change on either side reaches the other with the next exchange, whoever starts it.
	b.do(t, 200, peers, "PUT", layout, "{"+peers+"}")
	b.do(t, 200, "", "POST", "/api/v1/overview/sync", "")
	a.do(t, 200, peers, "GET", page, "")
	a.do(t, 200, storage, "PUT", layout, "{"+storage+"}")
	b.do(t, 200, storage, "POST", "/api/v1/overview/sync", "")
	b.do(t, 200, peers, "POST", "/api/v1/overview/undo", "")
	a.do(t, 200, peers, "POST", "/api/v1/overview/sync", "")

	// Switching it off there is noticed here.
	b.do(t, 200, `"auto":false`, "DELETE", toA, "")
	a.do(t, 200, `"auto":false`, "GET", page, "")
	b.do(t, 200, wake, "PUT", layout, "{"+wake+"}")
	a.do(t, 200, peers, "POST", "/api/v1/overview/sync", "")

	// By hand, once, in either direction.
	a.do(t, 200, wake, "POST", toB, `{}`)
	a.do(t, 200, storage, "PUT", layout, "{"+storage+"}")
	b.do(t, 200, wake, "GET", page, "")
	a.do(t, 200, storage, "POST", toB, `{"to":true}`)
	b.do(t, 200, storage, "GET", page, "")
	b.do(t, 200, `"auto":false`, "GET", page, "")

	for _, want := range []string{"syncOnByPeer", "syncByPeer", "syncOff"} {
		found := false
		for _, e := range b.record.Recent("", 50) {
			found = found || e.Action == want
		}
		if !found {
			t.Errorf("%s is not journaled", want)
		}
	}

	// Without the token of a pairing there is nothing here.
	for _, token := range []string{"", "Bearer guess"} {
		if code, body := stranger(t, a, "POST", "/peer/v1/overview", `{"op":"read","account":"alice"}`, token); code != http.StatusNotFound || strings.Contains(body, "widgets") {
			t.Fatalf("a stranger got %d %s", code, body)
		}
	}
}

func TestAPeerCannotReachOrdinaryAccountsOrSendNonsense(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	pairPanels(t, a, b)
	ask := func(body map[string]any) string {
		err := a.store.Ask(context.Background(), onlyPeer(t, a).ID, "/peer/v1/overview", body, nil)
		if err == nil {
			return ""
		}
		return err.Error()
	}
	copyOf := func(parts map[string]any) map[string]any {
		return map[string]any{"op": "copy", "account": "alice", "link": map[string]bool{"look": true, "devices": true}, "parts": parts}
	}
	at := map[string]string{"widgets": "2030-01-01T00:00:00Z"}
	for name, body := range map[string]map[string]any{
		"noAccount":   {"op": "read", "account": "bob"},
		"notLinked":   {"op": "exchange", "account": "alice"},
		"syncInvalid": {"op": "elsewhere", "account": "alice"},
	} {
		if got := ask(body); !strings.Contains(got, name) {
			t.Errorf("%v: %q, want %s", body, got, name)
		}
	}
	for _, parts := range []map[string]any{
		{"widgets": []map[string]string{{"id": "../x", "size": "full"}}, "changed": at},
		{"devices": []map[string]string{{"name": "NAS", "mac": "nonsense"}}, "changed": at},
		{"look": map[string]string{"theme": "pink"}, "changed": at},
	} {
		if got := ask(copyOf(parts)); !strings.Contains(got, "syncInvalid") {
			t.Errorf("%v: %q", parts, got)
		}
	}
	for _, part := range []string{"widgets", "devices", "look"} {
		late := map[string]any{"changed": map[string]string{part: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}}
		if got := ask(copyOf(late)); !strings.Contains(got, "clockAhead") {
			t.Errorf("%s changed in an hour: %q", part, got)
		}
	}
	b.do(t, 200, `"widgets":null`, "GET", "/api/v1/overview", "")
}

// What another panel replaced comes back as a whole.
func TestUndoBringsBackTheDevicesToo(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	pairPanels(t, a, b)
	const page = "/api/v1/overview"
	const nas, wake = `"devices":[{"name":"NAS","mac":"02:00:00:00:00:01"}]`, `"widgets":[{"id":"wake","size":"half"}]`
	b.do(t, 200, "", "PUT", page+"/devices", "{"+nas+"}")
	b.do(t, 200, "", "PUT", page+"/layout", "{"+wake+"}")
	now := time.Now().UTC().Format(time.RFC3339Nano)
	err := a.store.Ask(context.Background(), onlyPeer(t, a).ID, "/peer/v1/overview", map[string]any{"op": "copy", "account": "alice", "link": map[string]bool{"devices": true},
		"parts": map[string]any{"widgets": []any{}, "devices": []any{}, "changed": map[string]string{"widgets": now, "devices": now}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	b.do(t, 200, `"devices":[]`, "GET", page, "")
	b.do(t, 200, `"layout":true,"devices":true`, "GET", page, "")
	got := b.do(t, 200, nas, "POST", page+"/undo", "")
	if !strings.Contains(got, wake) || strings.Contains(got, `"previous"`) {
		t.Fatal(got)
	}
}

// A panel from before the sync answers its unknown path like an empty server.
func TestSyncWithAnOlderPanelSaysSo(t *testing.T) {
	a, b := newPanel(t, "t200"), newPanel(t, "ubuntu")
	pairPanels(t, a, b)
	b.old.Store(true)
	a.do(t, 409, "outdated", "PUT", "/api/v1/overview/sync/"+onlyPeer(t, a).ID, `{}`)
	b.old.Store(false)
	b.server.Close()
	a.do(t, 409, "unreached", "PUT", "/api/v1/overview/sync/"+onlyPeer(t, a).ID, `{}`)
}
