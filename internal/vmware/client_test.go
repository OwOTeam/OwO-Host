package vmware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequest(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "test" || p != "fixture" || r.Header.Get("Accept") != Media || r.URL.Path != "/api/vms" {
			t.Error("wrong request")
		}
		w.Write([]byte("[]"))
	}))
	defer s.Close()
	c, e := New(s.URL, "test", "fixture")
	if e != nil {
		t.Fatal(e)
	}
	_, status := c.Read(context.Background())
	if status != "connected" {
		t.Fatal(status)
	}
}
