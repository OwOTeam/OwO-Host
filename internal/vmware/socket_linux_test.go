package vmware

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestUnixSocketAuth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vmrest.sock")
	listener, e := net.Listen("unix", path)
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "operator" || p != "fixture" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path != "/api/vms" || r.Header.Get("Accept") != Media {
			t.Error("wrong request")
		}
		w.Write([]byte("[]"))
	}))
	server.Listener.Close()
	server.Listener = listener
	server.Start()
	defer server.Close()
	for _, tc := range []struct{ password, status string }{{"fixture", "connected"}, {"bad", "unauthorized"}} {
		c, e := New("unix://"+path, "operator", tc.password)
		if e != nil {
			t.Fatal(e)
		}
		if _, status := c.Read(context.Background()); status != tc.status {
			t.Fatal(status)
		}
	}
}
