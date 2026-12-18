package cloudflare

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"owohost/internal/ddns"
)

const token = "test-token-0123456789"

// serve answers with the given status and body, and keeps the last request.
func serve(t *testing.T, status int, body string) (*Client, *http.Request, *map[string]any) {
	t.Helper()
	var last http.Request
	var sent map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last = *r
		sent = nil
		if data, _ := io.ReadAll(r.Body); len(data) > 0 {
			json.Unmarshal(data, &sent)
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	c := New()
	c.Base = server.URL
	return c, &last, &sent
}

func TestFindAsksForTheExactName(t *testing.T) {
	c, last, _ := serve(t, 200, `{"success":true,"result":[{"id":"r1","type":"A","name":"Home.example.com","content":"203.0.113.9","proxied":true,"ttl":1}]}`)
	found, err := c.Find(t.Context(), token, "z1", "A", "home.example.com")
	if err != nil || len(found) != 1 || found[0] != (ddns.Record{ID: "r1", Type: "A", Name: "Home.example.com", Content: "203.0.113.9", Proxied: true}) {
		t.Fatalf("%+v %v", found, err)
	}
	if last.URL.Path != "/zones/z1/dns_records" || last.URL.Query().Get("name.exact") != "home.example.com" || last.URL.Query().Get("type") != "A" || last.Header.Get("Authorization") != "Bearer "+token {
		t.Fatalf("%s %v", last.URL, last.Header)
	}
	// Records that were not asked for mean the filter did not work; creating one now would be wrong.
	if _, err := c.Find(t.Context(), token, "z1", "A", "other.example.com"); err == nil {
		t.Fatal("an answer to another question must not read as no record")
	}
}

func TestWritesSendOnlyWhatChanges(t *testing.T) {
	c, last, sent := serve(t, 200, `{"success":true,"result":{}}`)
	r := ddns.Record{ID: "r1", Type: "A", Name: "home.example.com", Content: "203.0.113.9", Proxied: true}
	if err := c.Update(t.Context(), token, "z1", r, nil); err != nil {
		t.Fatal(err)
	}
	if last.Method != "PATCH" || last.URL.Path != "/zones/z1/dns_records/r1" || len(*sent) != 3 || (*sent)["content"] != "203.0.113.9" {
		t.Fatalf("%s %s %v", last.Method, last.URL, *sent)
	}
	for proxied, ttl := range map[bool]float64{true: 1, false: 60} {
		r.Proxied = proxied
		if err := c.Create(t.Context(), token, "z1", r); err != nil || last.Method != "POST" || (*sent)["ttl"] != ttl || (*sent)["proxied"] != proxied {
			t.Fatalf("%v %s %v", err, last.Method, *sent)
		}
	}
}

// The first two answers are what the real API says to made-up tokens.
func TestFailuresGetACode(t *testing.T) {
	for _, x := range []struct {
		status int
		body   string
		code   string
		detail string
	}{
		{400, `{"success":false,"errors":[{"code":6003,"message":"Invalid request headers"}],"result":null}`, ddns.CodeTokenRejected, "6003"},
		{403, `{"success":false,"errors":[{"code":9109,"message":"Invalid access token"}],"result":null}`, ddns.CodeTokenRejected, "Invalid access token"},
		{403, `{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`, ddns.CodeNoPermission, "10000"},
		{429, `{"success":false,"errors":[]}`, ddns.CodeRateLimited, ""},
		{400, `{"success":false,"errors":[{"code":81053,"message":"A CNAME record with that host already exists."}]}`, ddns.CodeProvider, "CNAME"},
		{502, `<html>bad gateway</html>`, ddns.CodeProvider, "HTTP 502"},
	} {
		c, _, _ := serve(t, x.status, x.body)
		_, err := c.Zones(t.Context(), token)
		var e *ddns.Error
		if !errors.As(err, &e) || e.Code != x.code || !strings.Contains(e.Detail, x.detail) {
			t.Errorf("%d: %v", x.status, err)
		}
		if strings.Contains(err.Error(), token) {
			t.Error("the token must not be in the error")
		}
	}
	c, _, _ := serve(t, 200, "")
	c.Base = "http://127.0.0.1:1"
	var e *ddns.Error
	if _, err := c.Zones(t.Context(), token); !errors.As(err, &e) || e.Code != ddns.CodeOffline {
		t.Fatal(err)
	}
}

func TestZonesFollowPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		io.WriteString(w, `{"success":true,"result":[{"id":"z`+page+`","name":"p`+page+`.example"}],"result_info":{"total_pages":3}}`)
	}))
	defer server.Close()
	c := New()
	c.Base = server.URL
	zones, err := c.Zones(t.Context(), token)
	if err != nil || len(zones) != 3 || zones[2] != (ddns.Zone{ID: "z3", Name: "p3.example"}) {
		t.Fatalf("%v %v", zones, err)
	}
}

func TestListKeepsAddressRecordsAcrossPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			io.WriteString(w, `{"success":true,"result":[{"id":"r1","type":"A","name":"home.example.com","content":"203.0.113.1","proxied":false},{"id":"r2","type":"CNAME","name":"blog.example.com","content":"example.com"}],"result_info":{"total_pages":2}}`)
			return
		}
		io.WriteString(w, `{"success":true,"result":[{"id":"r3","type":"AAAA","name":"home.example.com","content":"2001:db8::1","proxied":true},{"id":"r4","type":"TXT","name":"example.com","content":"v=spf1"}],"result_info":{"total_pages":2}}`)
	}))
	defer server.Close()
	c := New()
	c.Base = server.URL
	got, err := c.List(t.Context(), token, "z1")
	if err != nil || len(got) != 2 || got[0].ID != "r1" || got[1].ID != "r3" || !got[1].Proxied {
		t.Fatalf("%+v %v", got, err)
	}
}
