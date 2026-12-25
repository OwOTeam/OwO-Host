package terminal

import (
	"errors"
	"testing"
	"time"
)

type fake struct{ closed int }

func (f *fake) Read([]byte) (int, error)    { return 0, nil }
func (f *fake) Write(p []byte) (int, error) { return len(p), nil }
func (f *fake) Close() error                { f.closed++; return nil }
func (f *fake) Resize(int, int) error       { return nil }

type ending struct {
	id, reason string
}

func newTable(alive map[string]bool) (*Table, *[]ending, *time.Time) {
	var ended []ending
	now := time.Now()
	t := NewTable(func(owner string) bool { return alive[owner] }, func(i Info, reason string) {
		ended = append(ended, ending{i.ID, reason})
	})
	t.now = func() time.Time { return now }
	return t, &ended, &now
}

func TestOwnersAreLimitedAndKeptApart(t *testing.T) {
	table, _, _ := newTable(map[string]bool{"a": true, "b": true})
	var ids []string
	for range MaxPerOwner {
		id, err := table.Add("a", "1.2.3.4", "bash", &fake{})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if _, err := table.Add("a", "1.2.3.4", "bash", &fake{}); !errors.Is(err, ErrTooMany) {
		t.Fatal("one login may not open more than MaxPerOwner terminals", err)
	}
	if _, err := table.Add("b", "1.2.3.4", "bash", &fake{}); err != nil {
		t.Fatal("another login has its own limit", err)
	}
	if _, err := table.Attach("b", ids[0]); !errors.Is(err, ErrNotFound) {
		t.Fatal("another login must not reach this terminal", err)
	}
	if _, err := table.Attach("a", ids[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := table.Attach("a", ids[0]); !errors.Is(err, ErrAttached) {
		t.Fatal("a terminal has one connection at a time", err)
	}
}

func TestSweepClosesWhatShouldEnd(t *testing.T) {
	alive := map[string]bool{"a": true, "gone": true}
	table, ended, now := newTable(alive)
	busy, _ := table.Add("a", "", "busy", &fake{})
	table.Attach("a", busy)
	idle, _ := table.Add("a", "", "idle", &fake{})
	table.Attach("a", idle)
	unused, _ := table.Add("a", "", "unused", &fake{})
	orphan := &fake{}
	gone, _ := table.Add("gone", "", "orphan", orphan)
	table.Attach("gone", gone)

	*now = now.Add(attachLimit + time.Second)
	alive["gone"] = false
	table.Sweep()
	*now = now.Add(IdleAfter - attachLimit)
	table.Touch(busy)
	table.Sweep()

	want := map[string]string{unused: "notAttached", gone: "signedOut", idle: "idle"}
	if len(*ended) != len(want) {
		t.Fatalf("ended %v", *ended)
	}
	for _, e := range *ended {
		if want[e.id] != e.reason {
			t.Errorf("%s ended as %q, want %q", e.id, e.reason, want[e.id])
		}
	}
	if orphan.closed != 1 {
		t.Fatal("a terminal whose login ended must be closed")
	}
	if !table.Owned("a", busy) {
		t.Fatal("a terminal in use stays open")
	}
	table.Close(busy, "closed")
	table.Close(busy, "closed")
	if len(*ended) != len(want)+1 {
		t.Fatal("closing twice reports once")
	}
}

type hanging struct {
	fake
	release chan struct{}
}

func (h *hanging) Close() error { <-h.release; return nil }

type telling struct {
	fake
	closed chan struct{}
}

func (f *telling) Close() error { f.closed <- struct{}{}; return nil }

// A host that no longer answers must not keep the terminals of people who signed out open.
func TestATerminalThatHangsDoesNotKeepOthersOpen(t *testing.T) {
	defer func(d time.Duration) { closeWait = d }(closeWait)
	closeWait = 50 * time.Millisecond
	table, _, _ := newTable(map[string]bool{})
	stuck := &hanging{release: make(chan struct{})}
	defer close(stuck.release)
	table.Add("gone", "", "stuck", stuck)
	closed := make(chan struct{}, 3)
	for range 3 {
		table.Add("gone too", "", "other", &telling{closed: closed})
	}
	swept := make(chan struct{})
	go func() { table.Sweep(); close(swept) }()
	select {
	case <-swept:
	case <-time.After(5 * time.Second):
		t.Fatal("the sweep hangs with the terminal")
	}
	for range 3 {
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			t.Fatal("another terminal stays open")
		}
	}
}
