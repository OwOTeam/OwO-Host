package vmware

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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

func TestOnlyTheOwnUsersVMRestIsTrusted(t *testing.T) {
	me := os.Getuid()
	c, err := New("unix:///nowhere", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, uid := range []int{0, me} {
		if err := c.ownVMRest(uid, nil); err != nil {
			t.Errorf("user %d: %v", uid, err)
		}
	}
	if err := c.ownVMRest(me+1, nil); err == nil || !strings.Contains(err.Error(), "neither the panel's user") {
		t.Errorf("another user: %v", err)
	}
	if c.ownVMRest(-1, errors.New("no answer")) == nil {
		t.Error("an unknown user is trusted")
	}
	// owohostctl doctor asks as root, or as someone else, for the panel's user.
	c.Owner = me + 1
	if c.ownVMRest(me+1, nil) != nil || c.ownVMRest(0, nil) != nil || (me != 0 && c.ownVMRest(me, nil) == nil) {
		t.Error("the owner given does not count")
	}
}

// A socket somebody else opened gets no request, so not the account either, and the log says why.
func TestAnotherUsersSocketGetsNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vmrest.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked.Add(1); w.Write([]byte("[]")) })}
	go server.Serve(listener)
	defer server.Close()
	var log bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer func(real func(net.Conn) (int, error)) { peerUID = real }(peerUID)
	peerUID = func(net.Conn) (int, error) { return os.Getuid() + 1, nil }
	c, err := New("unix://"+path, "operator", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if _, status := c.Read(context.Background()); status != "offline" || asked.Load() != 0 {
		t.Fatalf("%s, %d requests", status, asked.Load())
	}
	if !strings.Contains(log.String(), "neither the panel's user") || strings.Contains(log.String(), "fixture") {
		t.Fatalf("%s", log.String())
	}
}
