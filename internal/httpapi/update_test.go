package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"owohost/internal/journal"
	"owohost/internal/update"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckSaysWhatTheButtonDid(t *testing.T) {
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"tag_name": "v1.0.0"})
	}))
	defer github.Close()
	mux := http.NewServeMux()
	u := update.New(update.Options{API: github.URL, Enabled: true, DataDir: t.TempDir(), Exe: "owohost"})
	RegisterUpdate(mux, u, false, journal.Open(""), func() {})
	check := func() checkOutcome {
		t.Helper()
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest("POST", "/api/v1/update/check", nil))
		var body struct {
			Current string       `json:"current"`
			Check   checkOutcome `json:"check"`
		}
		if res.Code != 200 || json.NewDecoder(res.Body).Decode(&body) != nil || body.Current == "" {
			t.Fatalf("check: %d %s", res.Code, res.Body)
		}
		return body.Check
	}
	if got := check(); got.Result != "checked" {
		t.Fatalf("first click: %+v", got)
	}
	if got := check(); got.Result != "throttled" || got.RetryIn < 1 || got.RetryIn > 15 {
		t.Fatalf("a second click within 15 seconds must say how long to wait: %+v", got)
	}
}

func TestRestartWaitsAndRunsOnce(t *testing.T) {
	old := restartDelay
	restartDelay = 50 * time.Millisecond
	defer func() { restartDelay = old }()
	var p pendingRestart
	if p.now() {
		t.Fatal("nothing was installed, so there is nothing to restart")
	}
	var runs atomic.Int32
	p.schedule(func() { runs.Add(1) })
	p.schedule(func() { runs.Add(10) })
	if runs.Load() != 0 {
		t.Fatal("the restart must wait so the page can warn the administrator")
	}
	if !p.now() {
		t.Fatal("going ahead sooner must work while a restart is waiting")
	}
	time.Sleep(120 * time.Millisecond)
	if got := runs.Load(); got != 1 {
		t.Fatalf("restart ran %d times; want once", got)
	}
}

func TestRestartNeedsAPendingUpdate(t *testing.T) {
	mux := http.NewServeMux()
	RegisterUpdate(mux, update.New(update.Options{DataDir: t.TempDir(), Exe: "owohost"}), true, journal.Open(""), func() {
		t.Error("nothing was installed")
	})
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest("POST", "/api/v1/update/restart", nil))
	if res.Code != http.StatusConflict {
		t.Fatalf("got %d", res.Code)
	}
}
