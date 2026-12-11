package vmware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"owovm/internal/manage"
	"reflect"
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

func TestParseSnapshotsTree(t *testing.T) {
	got := parseSnapshots("Total snapshots: 4\r\nbase\r\n  child a\r\n    grandchild\r\n  child b\r\nsecond root\r\n")
	want := []manage.Snapshot{{Name: "base"}, {Name: "child a", Depth: 1}, {Name: "grandchild", Depth: 2}, {Name: "child b", Depth: 1}, {Name: "second root"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if len(parseSnapshots("Total snapshots: 0\n")) != 0 {
		t.Fatal("no snapshots")
	}
}

func TestRegisterAndDeleteUseTheirRoutes(t *testing.T) {
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.Path+" "+string(body))
		if r.Method == "DELETE" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"id":"new","path":"/x/Lab.vmx"}`))
	}))
	defer server.Close()
	c, err := New(server.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if id, code := c.Register(context.Background(), "Lab", "/x/Lab.vmx"); id != "new" || code != "" {
		t.Fatal(id, code)
	}
	if code := c.Delete(context.Background(), "new"); code != "" {
		t.Fatal(code)
	}
	want := []string{`POST /api/vms/registration {"name":"Lab","path":"/x/Lab.vmx"}`, "DELETE /api/vms/new "}
	if !reflect.DeepEqual(seen, want) {
		t.Fatalf("%q", seen)
	}
	if _, code := c.Snapshots(context.Background(), "/x/Lab.vmx"); code != "unsupported" {
		t.Fatal("without vmrun there are no snapshots:", code)
	}
}
