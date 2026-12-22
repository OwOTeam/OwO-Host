package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"owohost/internal/journal"
	"owohost/internal/vmware"
)

// A forward that exists may belong to someone's working setup: it is replaced only on request.
func TestAPortForwardIsNotReplacedUnasked(t *testing.T) {
	var written []string
	vmrest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			written = append(written, r.URL.Path)
		}
		fmt.Fprint(w, `{"num":1,"port_forwardings":[{"port":2222,"protocol":"tcp","desc":"ssh","guest":{"ip":"192.168.5.10","port":22}}]}`)
	}))
	defer vmrest.Close()
	client, err := vmware.New(vmrest.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	record := journal.Open("")
	mux := http.NewServeMux()
	RegisterNetworks(mux, client, record)
	put := func(route, extra string) (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/v1/networks/vmnet8/forwards/"+route, strings.NewReader(`{"guestIp":"192.168.5.11","guestPort":22`+extra+`}`)))
		body, _ := io.ReadAll(w.Body)
		return w.Code, string(body)
	}
	if status, body := put("tcp/2222", ""); status != 409 || !strings.Contains(body, "exists") || len(written) != 0 || len(record.Recent("", 9)) != 0 {
		t.Fatal(status, body, written)
	}
	if status, body := put("tcp/2222", `,"replace":true`); status != 200 || len(written) != 1 {
		t.Fatal(status, body, written)
	}
	if status, body := put("udp/2222", ""); status != 200 || len(written) != 2 {
		t.Fatal("another protocol is another forward:", status, body)
	}
}
