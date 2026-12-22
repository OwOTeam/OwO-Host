package alert

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type receiver struct {
	mu     sync.Mutex
	bodies []string
	status int
	srv    *httptest.Server
}

func newReceiver(status int) *receiver {
	r := &receiver{status: status}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.bodies = append(r.bodies, string(raw))
		code := r.status
		r.mu.Unlock()
		w.WriteHeader(code)
	}))
	return r
}

func (r *receiver) count() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.bodies) }

func newManager(t *testing.T, dir string, urls ...string) (*Manager, *Inputs) {
	t.Helper()
	var channels []Channel
	for _, u := range urls {
		c, err := ParseChannel("text=" + u + "/hook/KEY")
		if err != nil {
			t.Fatal(err)
		}
		channels = append(channels, c)
	}
	in := &Inputs{Now: t0, InventoryStatus: "connected", InventoryKnown: true, PowerDone: map[string]time.Time{}}
	m := NewManager(dir, "debian", channels, func(now time.Time) Inputs { in.Now = now; return *in })
	m.Sleep = func(context.Context, time.Duration) {}
	m.Now = func() time.Time { return in.Now }
	return m, in
}

// tick evaluates once and lets the channels have what is waiting for them.
func tick(m *Manager) {
	m.Tick(context.Background())
	drain(m)
}

func drain(m *Manager) {
	for len(m.queue) > 0 {
		m.deliver(context.Background(), <-m.queue)
	}
}

func TestManagerSendsOnceAndRecordsTheHistory(t *testing.T) {
	good, bad := newReceiver(200), newReceiver(500)
	defer good.srv.Close()
	defer bad.srv.Close()
	m, in := newManager(t, t.TempDir(), good.srv.URL, bad.srv.URL)

	in.Machines = []Machine{{ID: "1", Name: "prod", Power: "poweredOn", Protected: true}}
	tick(m)
	in.Now, in.Machines = t0.Add(5*time.Second), []Machine{{ID: "1", Name: "prod", Power: "poweredOff", Protected: true}}
	tick(m)
	tick(m) // nothing changed: nothing is sent

	if good.count() != 1 || !strings.Contains(good.bodies[0], "[严重] 虚拟机 prod 意外停止") {
		t.Fatalf("good channel: %v", good.bodies)
	}
	if bad.count() != 3 {
		t.Fatalf("a failing channel is tried three times, got %d", bad.count())
	}
	v := m.View()
	if len(v.Active) != 1 || len(v.History) != 1 || v.History[0].Delivered != 1 || v.History[0].Failed != 1 {
		t.Fatalf("%+v", v)
	}
	if !v.Channels[0].OK || v.Channels[1].OK || !strings.Contains(v.Channels[1].Error, "HTTP 500") || v.Channels[1].LastAt == nil {
		t.Fatalf("%+v", v.Channels)
	}
	for _, c := range v.Channels {
		if strings.Contains(c.Label+c.Error, "KEY") {
			t.Fatalf("the key leaked: %+v", c)
		}
	}
	// Recovery is announced too, and the history lists newest first.
	in.Now, in.Machines = t0.Add(time.Minute), []Machine{{ID: "1", Name: "prod", Power: "poweredOn", Protected: true}}
	tick(m)
	v = m.View()
	if good.count() != 2 || len(v.Active) != 0 || len(v.History) != 2 || v.History[0].Kind != "resolved" {
		t.Fatalf("%d %+v", good.count(), v)
	}
}

func TestHistorySurvivesARestartAndRotates(t *testing.T) {
	dir := t.TempDir()
	m, in := newManager(t, dir)
	in.Machines = []Machine{{ID: "1", Name: "a", Power: "poweredOn"}}
	tick(m)
	in.Machines = []Machine{{ID: "1", Name: "a", Power: "poweredOff"}}
	tick(m)
	again, _ := newManager(t, dir)
	if h := again.View().History; len(h) != 1 || h[0].Key != "vm:1" {
		t.Fatalf("%+v", h)
	}
	if info, err := os.Stat(filepath.Join(dir, "alerts.jsonl")); err != nil || (os.PathSeparator == '/' && info.Mode().Perm() != 0o600) {
		t.Fatalf("%v %v", info, err)
	}
	m.size = maxFile
	m.record(Record{Event: Event{Alert: Alert{Key: "x"}, Kind: "firing"}})
	if _, err := os.Stat(filepath.Join(dir, "alerts.1.jsonl")); err != nil {
		t.Fatalf("no rotation: %v", err)
	}
}

func TestNoChannelsStillTracksAlerts(t *testing.T) {
	m, in := newManager(t, "")
	in.Machines = []Machine{{ID: "1", Name: "a", Power: "poweredOn"}}
	tick(m)
	in.Machines = []Machine{{ID: "1", Name: "a", Power: "poweredOff"}}
	tick(m)
	v := m.View()
	if len(v.Channels) != 0 || len(v.Active) != 1 || v.History[0].Delivered != 0 {
		t.Fatalf("the page must still show the alert without any channel: %+v", v)
	}
}

func TestTestMessageReachesEveryChannel(t *testing.T) {
	good, bad := newReceiver(200), newReceiver(403)
	defer good.srv.Close()
	defer bad.srv.Close()
	m, _ := newManager(t, "", good.srv.URL, bad.srv.URL)
	results := m.Test(context.Background())
	if len(results) != 2 || !results[0].OK || results[1].OK || !strings.Contains(results[1].Error, "403") {
		t.Fatalf("%+v", results)
	}
	if !strings.Contains(good.bodies[0], "这是一条测试消息") {
		t.Fatalf("%v", good.bodies)
	}
	if h := m.View().History; len(h) != 0 {
		t.Fatal("a test message is not an alert and stays out of the history")
	}
}

func TestRunStopsWithItsContext(t *testing.T) {
	m, _ := newManager(t, "")
	ctx, stop := context.WithCancel(context.Background())
	ticks := 0
	m.Sleep = func(context.Context, time.Duration) {
		ticks++
		if ticks == 3 {
			stop()
		}
	}
	m.Run(ctx)
	if ticks != 3 {
		t.Fatalf("%d", ticks)
	}
}

func TestFirstRunCreatesTheDataDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not", "yet")
	m, in := newManager(t, dir)
	in.Machines = []Machine{{ID: "1", Name: "a", Power: "poweredOn"}}
	tick(m)
	in.Machines = []Machine{{ID: "1", Name: "a", Power: "poweredOff"}}
	tick(m)
	again, _ := newManager(t, dir)
	if len(again.View().History) != 1 {
		t.Fatal("the alert must be saved even though the directory did not exist")
	}
}

func TestWatchersHearOnlyChanges(t *testing.T) {
	m, in := newManager(t, t.TempDir())
	var heard []int
	m.OnChange(func(active []Alert) { heard = append(heard, len(active)) })
	in.Machines = []Machine{{ID: "1", Name: "prod", Power: "poweredOn", Protected: true}}
	tick(m)
	in.Now, in.Machines = t0.Add(5*time.Second), []Machine{{ID: "1", Name: "prod", Power: "poweredOff", Protected: true}}
	tick(m)
	tick(m)
	in.Now, in.Machines = t0.Add(time.Minute), []Machine{{ID: "1", Name: "prod", Power: "poweredOn", Protected: true}}
	tick(m)
	if fmt.Sprint(heard) != "[1 0]" {
		t.Fatalf("heard %v", heard)
	}
}

// A channel that hangs must not keep the lights and the buzzer, or the next reading, waiting.
func TestADeadChannelDelaysNothingElse(t *testing.T) {
	release := make(chan struct{})
	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer dead.Close()
	defer close(release)
	dir := t.TempDir()
	m, in := newManager(t, dir, dead.URL)
	heard := make(chan int, 4)
	m.OnChange(func(active []Alert) { heard <- len(active) })
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	readings := 0
	var during View
	m.Sleep = func(context.Context, time.Duration) {
		readings++
		power := "poweredOn"
		if readings%2 == 1 {
			power = "poweredOff"
		}
		in.Machines = []Machine{{ID: "1", Name: "prod", Power: power}}
		if readings == 4 {
			during = m.View()
			stop()
		}
	}
	in.Machines = []Machine{{ID: "1", Name: "prod", Power: "poweredOn"}}
	m.Run(ctx)
	if got := fmt.Sprint(<-heard, <-heard, <-heard); got != "1 0 1" {
		t.Fatal(got)
	}
	if h := during.History; len(h) != 3 || !h[0].Pending || h[0].Failed != 0 {
		t.Fatalf("%+v", h)
	}
}

func TestPendingRecordsAreSettled(t *testing.T) {
	good := newReceiver(200)
	defer good.srv.Close()
	dir := t.TempDir()
	m, _ := newManager(t, dir, good.srv.URL)
	event := func(key string) Event { return Event{Alert: Alert{Key: key}, Kind: "firing", At: t0} }
	m.send(event("sent"))
	drain(m)
	m.send(event("lost")) // and the panel stops here
	again, _ := newManager(t, dir)
	h := again.View().History
	if len(h) != 2 || h[0].Key != "lost" || h[0].Pending || h[0].Failed != 1 || h[1].Pending || h[1].Delivered != 1 {
		t.Fatalf("%+v", h)
	}
	for i := range maxQueue + 1 { // one is waiting already
		m.send(event(fmt.Sprint(i)))
	}
	if h := m.View().History; len(m.queue) != maxQueue || h[0].Pending || h[0].Failed != 1 || !h[2].Pending {
		t.Fatalf("what does not fit counts as failed: %d %+v", len(m.queue), h[:3])
	}
}
