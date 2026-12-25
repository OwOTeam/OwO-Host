package overview

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// host is one panel; its nodes are the other panels by name.
type host struct {
	*Sync
	name  string
	nodes map[string]*host
	down  bool
	lacks bool // has no such administrator
}

func newHost(t *testing.T, name string) *host {
	t.Helper()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &host{name: name, nodes: map[string]*host{}}
	h.Sync = NewSync(store, func() []Node {
		var list []Node
		for id := range h.nodes {
			list = append(list, Node{ID: id, Name: id, Online: true})
		}
		return list
	}, func(ctx context.Context, node string, r Request) (Parts, error) {
		other := h.nodes[node]
		if h.down || other.down {
			return Parts{}, ErrUnreached
		}
		return other.Answer(ctx, Node{ID: h.name, Name: h.name}, r)
	}, func(context.Context, string) (bool, error) { return !h.lacks, nil })
	return h
}

func pair(a, b *host) { a.nodes[b.name], b.nodes[a.name] = b, a }

func (h *host) layout(t *testing.T, id string) {
	t.Helper()
	if _, err := h.Store.SetWidgets("alice", []Widget{{id, "half"}}); err != nil {
		t.Fatal(err)
	}
}

func (h *host) shows(t *testing.T, id string) {
	t.Helper()
	if p := h.Store.Get("alice"); len(p.Widgets) != 1 || p.Widgets[0].ID != id {
		t.Fatalf("%s shows %+v, want %s", h.name, p.Widgets, id)
	}
}

var ctx = context.Background()

func TestTheLastChangeWinsAfterTimeApart(t *testing.T) {
	a, b := newHost(t, "a"), newHost(t, "b")
	pair(a, b)
	a.layout(t, "net")
	if _, _, err := a.Connect(ctx, "alice", "b", Link{}, ""); !errors.Is(err, ErrDiffers) {
		t.Fatalf("different pages: %v", err)
	}
	if _, _, err := a.Connect(ctx, "alice", "b", Link{}, "theirs"); err != nil {
		t.Fatal(err)
	}
	if a.Store.Get("alice").Widgets != nil {
		t.Fatal("the other's page is the default one")
	}
	b.down = true
	a.layout(t, "first")
	b.layout(t, "second")
	a.Exchange(ctx, "alice")
	a.shows(t, "first")
	if v := a.View("alice"); v[0].Problem != "unreached" || !v[0].Auto {
		t.Fatalf("%+v", v)
	}
	b.down = false
	a.Exchange(ctx, "alice")
	a.shows(t, "second")
	b.shows(t, "second")
	if v := a.View("alice"); v[0].Problem != "" || v[0].At == nil {
		t.Fatalf("%+v", v)
	}
	// What was replaced can come back, on both.
	if p := a.Store.Get("alice"); p.Previous == nil || p.Previous.From != "b" || p.From != "b" {
		t.Fatalf("%+v", p)
	}
	a.Undo("alice")
	a.Exchange(ctx, "alice")
	b.shows(t, "first")
}

// A clock may be a little ahead: the last change made still wins.
func TestAClockAheadDoesNotFreezeThePage(t *testing.T) {
	a, b := newHost(t, "a"), newHost(t, "b")
	pair(a, b)
	a.Connect(ctx, "alice", "b", Link{}, "")
	a.Store.change("alice", func(p *Page) bool {
		p.Widgets, p.Changed.Widgets = []Widget{{"ahead", "half"}}, time.Now().Add(maxAhead-time.Minute)
		return true
	})
	a.Exchange(ctx, "alice")
	b.shows(t, "ahead")
	b.layout(t, "later")
	a.Exchange(ctx, "alice")
	a.shows(t, "later")
}

// Further ahead is refused, in either direction, and says why.
func TestAClockFarAheadIsRefused(t *testing.T) {
	a, b := newHost(t, "a"), newHost(t, "b")
	pair(a, b)
	b.layout(t, "mine")
	late := Parts{Widgets: []Widget{{"ahead", "half"}}, Changed: Changed{Widgets: time.Now().Add(maxAhead + time.Minute)}}
	if _, err := b.Answer(ctx, Node{ID: "a", Name: "a"}, Request{Op: "copy", Account: "alice", Parts: late}); !errors.Is(err, ErrClock) {
		t.Fatal(err)
	}
	ask := b.Ask
	b.Ask = func(context.Context, string, Request) (Parts, error) { return late, nil }
	if _, err := b.CopyFrom(ctx, "alice", "a", Link{}); !errors.Is(err, ErrClock) {
		t.Fatal(err)
	}
	b.Ask = ask
	b.shows(t, "mine")
}

// A time from a wrong clock that is already in the file does not keep the page from syncing.
func TestASavedTimeFarAheadRepairsItself(t *testing.T) {
	a, b := newHost(t, "a"), newHost(t, "b")
	pair(a, b)
	ahead := time.Now().UTC().AddDate(6900, 0, 0)
	a.Store.accounts["alice"] = Page{Widgets: []Widget{{"ahead", "half"}}, Changed: Changed{Widgets: ahead, Devices: ahead, Look: ahead}}
	if err := a.Store.save(a.Store.accounts); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(a.Store.path)
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.Store.accounts = reopened.accounts
	if _, _, err := a.Connect(ctx, "alice", "b", everything, "mine"); err != nil {
		t.Fatal(err)
	}
	b.shows(t, "ahead")
	b.layout(t, "later")
	a.Exchange(ctx, "alice")
	a.shows(t, "later")
	again, _ := Open(dir)
	for _, at := range []time.Time{again.accounts["alice"].Changed.Widgets, again.accounts["alice"].Changed.Devices, again.accounts["alice"].Changed.Look} {
		if at.After(time.Now().Add(maxAhead)) {
			t.Fatalf("still in the file: %v", at)
		}
	}
}

// Undo takes back the last replacement, whatever it covered, then the one before it.
func TestUndoCoversWhatWasReplaced(t *testing.T) {
	h := newHost(t, "b")
	from := Node{ID: "a", Name: "a"}
	nas := []Device{{"NAS", "aa:bb:cc:dd:ee:01"}}
	h.layout(t, "mine")
	h.Store.SetDevices("alice", nas)
	give := func(parts Parts, link Link) {
		t.Helper()
		if _, err := h.Answer(ctx, from, Request{Op: "copy", Account: "alice", Link: link, Parts: parts}); err != nil {
			t.Fatal(err)
		}
	}
	give(Parts{Widgets: []Widget{}, Changed: Changed{Widgets: time.Now().UTC(), Devices: time.Now().UTC()}}, Link{Devices: true})
	if r := h.Store.Get("alice").Replaced(); r == nil || !r.Layout || !r.Devices || r.From != "a" {
		t.Fatalf("%+v", r)
	}
	h.Undo("alice")
	h.shows(t, "mine")
	if p := h.Store.Get("alice"); !reflect.DeepEqual(p.Devices, nas) || p.Replaced() != nil {
		t.Fatalf("%+v", p)
	}
	// The layout first and the devices later: two steps back.
	give(Parts{Widgets: []Widget{{"theirs", "half"}}, Changed: Changed{Widgets: time.Now().UTC()}}, Link{})
	h.Store.change("alice", func(p *Page) bool {
		p.Previous = &Former{p.Previous.Widgets, p.Previous.From, p.Previous.At.Add(-time.Hour)}
		return true
	})
	give(Parts{Changed: Changed{Devices: time.Now().UTC()}}, Link{Devices: true})
	if r := h.Store.Get("alice").Replaced(); r == nil || r.Layout || !r.Devices {
		t.Fatalf("%+v", r)
	}
	h.Undo("alice")
	h.shows(t, "theirs")
	if p := h.Store.Get("alice"); !reflect.DeepEqual(p.Devices, nas) {
		t.Fatalf("%+v", p.Devices)
	}
	h.Undo("alice")
	h.shows(t, "mine")
}

func TestOptionalPartsStayWhereTheyAreUnlessChosen(t *testing.T) {
	a, b := newHost(t, "a"), newHost(t, "b")
	pair(a, b)
	dark, light := Look{"dark", "glass", "zh-CN", "eth0"}, Look{"light", "classic", "en", ""}
	nas, pc := Device{"NAS", "aa:bb:cc:dd:ee:01"}, Device{"PC", "aa:bb:cc:dd:ee:02"}
	a.Store.SetLook("alice", dark)
	b.Store.SetLook("alice", light)
	a.Store.SetDevices("alice", []Device{nas})
	b.Store.SetDevices("alice", []Device{pc})
	if _, _, err := a.Connect(ctx, "alice", "b", Link{}, ""); err != nil {
		t.Fatal(err) // the layouts are the same, the rest was not asked for
	}
	a.Exchange(ctx, "alice")
	if p := b.Store.Get("alice"); *p.Look != light || len(p.Devices) != 1 {
		t.Fatalf("%+v", p)
	}
	// Switched on later: the looks differ, so it asks; no device is lost.
	if _, _, err := a.Connect(ctx, "alice", "b", Link{Look: true, Devices: true}, ""); !errors.Is(err, ErrDiffers) {
		t.Fatal(err)
	}
	if _, _, err := a.Connect(ctx, "alice", "b", Link{Look: true, Devices: true}, "mine"); err != nil {
		t.Fatal(err)
	}
	for _, h := range []*host{a, b} {
		if p := h.Store.Get("alice"); *p.Look != dark || !reflect.DeepEqual(p.Devices, []Device{nas, pc}) {
			t.Fatalf("%s: %+v %+v", h.name, p.Look, p.Devices)
		}
	}
	// From then on a removal counts too, down to an empty list.
	b.Store.SetDevices("alice", nil)
	b.Exchange(ctx, "alice")
	if p := a.Store.Get("alice"); len(p.Devices) != 0 {
		t.Fatalf("%+v", p.Devices)
	}
}

func TestANodeThatJustAnsweredIsOnline(t *testing.T) {
	a, b := newHost(t, "a"), newHost(t, "b")
	pair(a, b)
	a.Nodes = func() []Node { return []Node{{ID: "b", Name: "b"}} } // not looked at yet
	if a.View("alice")[0].Online {
		t.Fatal("nobody has heard of it")
	}
	if err := a.CopyTo(ctx, "alice", "b", Link{}); err != nil {
		t.Fatal(err)
	}
	if v := a.View("alice")[0]; !v.Online || v.Auto || v.At != nil {
		t.Fatalf("%+v", v)
	}
}

func TestLinksEnd(t *testing.T) {
	a, b, c := newHost(t, "a"), newHost(t, "b"), newHost(t, "c")
	pair(a, b)
	pair(b, c)
	a.Connect(ctx, "alice", "b", Link{}, "")
	b.Connect(ctx, "alice", "c", Link{}, "")
	a.layout(t, "chain")
	a.Exchange(ctx, "alice")
	b.Exchange(ctx, "alice")
	c.shows(t, "chain") // a and c are not paired

	// The administrator is gone from b: it takes nothing more and a says why.
	b.lacks = true
	a.layout(t, "after")
	a.Exchange(ctx, "alice")
	b.shows(t, "chain")
	if v := a.View("alice"); v[0].Problem != "noAccount" {
		t.Fatalf("%+v", v)
	}
	b.lacks = false

	// Switched off while the other could not be reached: it notices when it asks.
	b.down = true
	a.Disconnect(ctx, "alice", "b")
	b.down = false
	b.Exchange(ctx, "alice")
	for _, v := range b.View("alice") {
		if v.Auto != (v.ID == "c") {
			t.Fatalf("%+v", v)
		}
	}
	a.shows(t, "after")

	// An unpaired panel takes its link along.
	delete(b.nodes, "c")
	b.prune()
	if len(b.Store.Get("alice").Links) != 0 {
		t.Fatalf("%+v", b.Store.Get("alice").Links)
	}
}

func TestAChangeGoesOutAtOnce(t *testing.T) {
	a, b := newHost(t, "a"), newHost(t, "b")
	pair(a, b)
	a.Connect(ctx, "alice", "b", Link{}, "")
	running, stop := context.WithCancel(ctx)
	defer stop()
	go a.Run(running)
	a.layout(t, "quick")
	a.Kick()
	for range 200 {
		if w := b.Store.Get("alice").Widgets; len(w) == 1 && w[0].ID == "quick" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the change did not arrive")
}
