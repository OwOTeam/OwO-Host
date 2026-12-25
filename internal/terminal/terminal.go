// Package terminal keeps the open terminals: who owns each, how many there are, and when an idle or
// orphaned one must close. It knows nothing about processes, SSH or browsers; adapters supply the
// Session and the transport.
package terminal

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"sync"
	"time"
)

const (
	MaxPerOwner = 4
	IdleAfter   = 30 * time.Minute
	attachLimit = 30 * time.Second // a terminal nobody connects to closes
	sweepEvery  = 5 * time.Second
)

// closeWait is how long the others wait for sessions that are slow to close.
var closeWait = 5 * time.Second

var (
	ErrTooMany  = errors.New("too many terminals")
	ErrNotFound = errors.New("no such terminal")
	ErrAttached = errors.New("terminal already in use")
)

// Session is a running shell: what is written goes to its input, what is read is its output.
type Session interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
}

// Info describes an open terminal for the operation journal.
type Info struct {
	ID      string
	Owner   string // the login session that opened it
	Client  string
	Label   string // what it is connected to, e.g. "本机 bash" or "ssh admin@10.0.0.5"
	Started time.Time
}

type entry struct {
	Info
	session  Session
	attached bool
	last     time.Time // last input
	once     sync.Once
}

// Table holds the open terminals. alive reports whether a login session may keep its terminals; closed is
// told once about every terminal that ends, with how long it ran and why.
type Table struct {
	alive  func(owner string) bool
	closed func(info Info, reason string)
	now    func() time.Time
	tell   sync.Mutex // closed is called for one terminal at a time

	mu      sync.Mutex
	entries map[string]*entry
	reasons map[string]string // why each recently closed terminal ended, until Reason reads it
}

func NewTable(alive func(owner string) bool, closed func(Info, string)) *Table {
	return &Table{alive: alive, closed: closed, now: time.Now, entries: map[string]*entry{}, reasons: map[string]string{}}
}

// Add registers a session that has just started.
func (t *Table) Add(owner, client, label string, s Session) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := 0
	for _, e := range t.entries {
		if e.Owner == owner {
			n++
		}
	}
	if n >= MaxPerOwner {
		return "", ErrTooMany
	}
	id := rand.Text()
	now := t.now()
	t.entries[id] = &entry{Info: Info{ID: id, Owner: owner, Client: client, Label: label, Started: now}, session: s, last: now}
	return id, nil
}

// Attach hands the session to one connection. Only its owner may attach, and only once.
func (t *Table) Attach(owner, id string) (Session, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[id]
	if !ok || e.Owner != owner {
		return nil, ErrNotFound
	}
	if e.attached {
		return nil, ErrAttached
	}
	e.attached = true
	return e.session, nil
}

// Touch records input, which keeps the terminal from closing as idle.
func (t *Table) Touch(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if e, ok := t.entries[id]; ok {
		e.last = t.now()
	}
}

// Close ends one terminal; reason goes to the journal. Closing twice is harmless.
func (t *Table) Close(id, reason string) {
	t.mu.Lock()
	e, ok := t.entries[id]
	delete(t.entries, id)
	t.mu.Unlock()
	if ok {
		t.finish(e, reason)
	}
}

// Owned reports whether id is open and belongs to owner.
func (t *Table) Owned(owner, id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[id]
	return ok && e.Owner == owner
}

// Reason returns, once, why terminal id was closed by the table; "" when it was not.
func (t *Table) Reason(id string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.reasons[id]
	delete(t.reasons, id)
	return r
}

func (t *Table) finish(e *entry, reason string) {
	e.once.Do(func() {
		t.mu.Lock()
		if e.attached {
			t.reasons[e.ID] = reason // its connection reads it as it closes
		}
		t.mu.Unlock()
		e.session.Close()
		if t.closed != nil {
			t.tell.Lock()
			defer t.tell.Unlock()
			t.closed(e.Info, reason)
		}
	})
}

// finishAll closes entries side by side and does not wait long: one that hangs must not keep the
// others open, nor those of the next sweep.
func (t *Table) finishAll(entries []*entry, reason func(*entry) string) {
	var all sync.WaitGroup
	for _, e := range entries {
		all.Go(func() { t.finish(e, reason(e)) })
	}
	done := make(chan struct{})
	go func() { all.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(closeWait):
	}
}

// take removes and returns the entries that match.
func (t *Table) take(match func(*entry) bool) []*entry {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []*entry
	for id, e := range t.entries {
		if match(e) {
			out = append(out, e)
			delete(t.entries, id)
		}
	}
	return out
}

// Sweep closes terminals whose login ended or lost its rights, that sat idle too long, or that nobody connected to.
func (t *Table) Sweep() {
	now := t.now()
	reasons := map[*entry]string{}
	t.finishAll(t.take(func(e *entry) bool {
		switch {
		case !t.alive(e.Owner):
			reasons[e] = "signedOut"
		case now.Sub(e.last) > IdleAfter:
			reasons[e] = "idle"
		case !e.attached && now.Sub(e.Started) > attachLimit:
			reasons[e] = "notAttached"
		default:
			return false
		}
		return true
	}), func(e *entry) string { return reasons[e] })
}

// Run sweeps until ctx ends, then closes everything.
func (t *Table) Run(ctx context.Context) {
	ticker := time.NewTicker(sweepEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.finishAll(t.take(func(*entry) bool { return true }), func(*entry) string { return "shutdown" })
			return
		case <-ticker.C:
			t.Sweep()
		}
	}
}
