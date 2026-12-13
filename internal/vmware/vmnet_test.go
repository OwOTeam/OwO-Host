package vmware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVMnetsAndForwards(t *testing.T) {
	var put string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", Media)
		switch r.Method + " " + r.URL.Path {
		case "GET /api/vmnet":
			io.WriteString(w, `{"num":1,"vmnets":[{"name":"vmnet8","type":"nat","dhcp":"true","subnet":"192.168.80.0","mask":"255.255.255.0"}]}`)
		case "GET /api/vmnet/vmnet8/portforward":
			io.WriteString(w, `{"num":1,"port_forwardings":[{"port":2222,"protocol":"tcp","desc":"ssh","guest":{"ip":"192.168.80.10","port":22}}]}`)
		case "PUT /api/vmnet/vmnet8/portforward/tcp/8080":
			body, _ := io.ReadAll(r.Body)
			put = string(body)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c, _ := New(server.URL, "", "")
	ctx := context.Background()
	nets, code := c.VMnets(ctx)
	if code != "" || len(nets) != 1 || nets[0].Type != "nat" {
		t.Fatal(nets, code)
	}
	forwards, code := c.PortForwards(ctx, "vmnet8")
	if code != "" || forwards[0].Guest.Port != 22 {
		t.Fatal(forwards, code)
	}
	if _, code := c.PortForwards(ctx, "../vms"); code != "invalid" {
		t.Fatal("network names are checked before they go into a route")
	}
	if code := c.SetPortForward(ctx, "vmnet8", "tcp", 8080, "192.168.80.10", 80, "web"); code != "" || put != `{"desc":"web","guestIp":"192.168.80.10","guestPort":80}` {
		t.Fatal(code, put)
	}
}
