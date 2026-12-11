package vmware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUntrustedCertificateIsReported(t *testing.T) {
	s := httptest.NewTLSServer(http.NotFoundHandler())
	defer s.Close()
	c, _ := New(s.URL, "", "")
	if _, status := c.Read(context.Background()); status != "certificate" {
		t.Fatal(status)
	}
}

func TestNetworkReadsFieldsIndependently(t *testing.T) {
	for _, tc := range []struct {
		name, nics, ip         string
		nicCode, ipCode, count int
		nicErr, ipErr          string
	}{
		{"configured", `{"num":1,"nics":[{"index":2,"type":"bridged","vmnet":"vmnet0","macAddress":"00:50:56:01:02:03"}]}`, `{"ip":"2001:db8::1"}`, 200, 200, 1, "", ""},
		{"powered off", `{"num":0,"nics":[]}`, "", 200, 409, 0, "", "stateConflict"},
		{"restricted", "", `{"ip":"2001:db8::1"}`, 403, 200, 0, "forbidden", ""},
		{"invalid", `{}`, "", 200, 401, 0, "invalid", "unauthorized"},
		{"no guest IP", `{"num":0,"nics":[]}`, `{"Code":118,"Message":"Unable to get the IP address"}`, 200, 500, 0, "", ""},
		{"server error", `{"num":0,"nics":[]}`, `{"Code":2,"Message":"Internal server error"}`, 200, 500, 0, "", "upstreamError"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				user, pw, ok := r.BasicAuth()
				if !ok || user != "operator" || pw != "fixture" || r.Header.Get("Accept") != Media || r.Method != "GET" {
					t.Error("wrong request")
				}
				switch r.URL.Path {
				case "/api/vms/id 1/nic":
					w.WriteHeader(tc.nicCode)
					w.Write([]byte(tc.nics))
				case "/api/vms/id 1/ip":
					w.WriteHeader(tc.ipCode)
					w.Write([]byte(tc.ip))
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
			}))
			defer s.Close()
			c, _ := New(s.URL, "operator", "fixture")
			got := c.Network(context.Background(), "id 1")
			if got.AdapterError != tc.nicErr || got.IPError != tc.ipErr || len(got.Adapters) != tc.count {
				t.Fatal(got)
			}
			if tc.ipCode == 200 && got.IP != "2001:db8::1" {
				t.Fatal(got.IP)
			}
			if tc.count == 1 && got.Adapters[0] != (Adapter{2, "bridged", "vmnet0", "00:50:56:01:02:03"}) {
				t.Fatal(got.Adapters)
			}
		})
	}
}
