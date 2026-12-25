package peer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newStore(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(Options{Dir: dir, Name: func() string { return "here" }, Self: func() (string, string) { return "", "" }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// paired is a store with one peer that answers every call with h.
func paired(t *testing.T, h http.HandlerFunc) *Store {
	t.Helper()
	server := httptest.NewTLSServer(h)
	t.Cleanup(server.Close)
	s := newStore(t, t.TempDir())
	s.list = append(s.list, &Peer{ID: "p", Name: "t200", URL: server.URL, TokenOut: "secret-token"})
	return s
}

func page(t *testing.T, s *Store) string {
	t.Helper()
	views, _ := s.List()
	data, _ := json.Marshal(views)
	return string(data)
}

// Another version, or a broken panel, may leave lists out. The page must still list the node, or
// it could not even be unpaired.
func TestAnIncompleteStatusLeavesThePageWorking(t *testing.T) {
	s := paired(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{}`) })
	s.Poll(context.Background(), time.Now())
	if got := page(t, s); !strings.Contains(got, `"gpus":[],"vms":[],"alerts":[]`) || !strings.Contains(got, `"name":"t200"`) {
		t.Fatal(got)
	}
	// Saved by a version that kept the gaps.
	dir := t.TempDir()
	old := newStore(t, dir)
	old.list = append(old.list, &Peer{ID: "p", Name: "t200", Status: &Status{}})
	if err := old.save(); err != nil {
		t.Fatal(err)
	}
	if got := page(t, newStore(t, dir)); !strings.Contains(got, `"gpus":[],"vms":[],"alerts":[]`) {
		t.Fatal(got)
	}
}

func TestAPeersNameIsCheckedInItsStatusToo(t *testing.T) {
	var name atomic.Value
	s := paired(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(Status{Name: name.Load().(string)})
	})
	for _, bad := range []string{"", strings.Repeat("x", 900_000), "a\r\nBcc: all@example.com"} {
		name.Store(bad)
		s.Poll(context.Background(), time.Now())
		if views, _ := s.List(); views[0].Name != "t200" || views[0].Status.Name != "t200" || !views[0].Online {
			t.Fatalf("%.80q: %.200v", bad, views[0])
		}
	}
	long := strings.Repeat("生", 40) // as long as a panel title may be
	name.Store(long)
	s.Poll(context.Background(), time.Now())
	if views, _ := s.List(); views[0].Name != long {
		t.Fatalf("a renamed node keeps its old name: %q", views[0].Name)
	}
}

// A paired panel must not choose what else this host calls, least of all with the token.
func TestRedirectsAreNotFollowed(t *testing.T) {
	var reached atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		io.WriteString(w, `{"name":"from-plain-http"}`)
	}))
	defer elsewhere.Close()
	s := paired(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
	})
	ctx := context.Background()
	s.Poll(ctx, time.Now())
	if views, _ := s.List(); views[0].Online || views[0].Status != nil {
		t.Fatalf("a redirect counts as an answer: %+v", views[0])
	}
	if _, err := s.Send(ctx, time.Now(), "p", "admin", "hello"); !errors.Is(err, ErrRefused) {
		t.Fatal(err)
	}
	_, shown, err := s.Certificate(ctx, s.list[0].URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PairWith(ctx, time.Now(), s.list[0].URL, shown, "CODE"); !errors.Is(err, ErrRefused) {
		t.Fatal(err)
	}
	s.Remove(ctx, "p")
	if reached.Load() != 0 {
		t.Fatalf("%d calls went where the peer sent them", reached.Load())
	}
}

func TestOrigin(t *testing.T) {
	for address, want := range map[string]string{
		" https://192.168.1.3:8780/k3f9x2ab ": "https://192.168.1.3:8780",
		"https://192.168.1.3:8780":            "https://192.168.1.3:8780",
		"https://user:pass@[fd00::1]:8780/x":  "https://[fd00::1]:8780",
		"http://192.168.1.3:8780":             "",
		"192.168.1.3:8780":                    "",
		"":                                    "",
	} {
		if got := Origin(address); got != want {
			t.Errorf("%q: %q, want %q", address, got, want)
		}
	}
}
