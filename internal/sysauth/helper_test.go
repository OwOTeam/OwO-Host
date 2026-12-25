//go:build !windows

package sysauth

import (
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"testing"

	"owohost/internal/auth"
	"owohost/internal/hostadmin"
)

func TestTheHelpersAnswersBecomeAccountsOrRefusals(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "agent.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/auth/verify", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"wrongPassword"}`))
	})
	mux.HandleFunc("GET /v1/auth/users/alice", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"name":"alice","uid":1001,"groups":["alice","sudo"],"super":true,"mark":"5f"}`))
	})
	mux.HandleFunc("GET /v1/auth/users/carol", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"name":"carol","uid":1003,"groups":[],"super":false}`)) // an older helper
	})
	mux.HandleFunc("GET /v1/auth/users/bob", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"noAccount"}`))
	})
	go http.Serve(ln, mux)
	v := New(hostadmin.NewClient(socket))
	ctx := context.Background()
	if _, err := v.Verify(ctx, "alice", "x"); !errors.Is(err, auth.ErrWrongPassword) {
		t.Fatal(err)
	}
	if a, err := v.Lookup(ctx, "alice"); err != nil || !a.Super || len(a.Groups) != 2 || a.Mark != "5f" {
		t.Fatalf("%+v %v", a, err)
	}
	if a, err := v.Lookup(ctx, "carol"); err != nil || a.Mark != "" {
		t.Fatalf("%+v %v", a, err)
	}
	if _, err := v.Lookup(ctx, "bob"); !errors.Is(err, auth.ErrNoAccount) {
		t.Fatal(err)
	}
	ln.Close()
	if _, err := New(hostadmin.NewClient(socket)).Verify(ctx, "alice", "x"); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatal("a stopped helper:", err)
	}
}
