package overview

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"owohost/internal/rescue"
)

// Link is what an account keeps the same on another panel besides the layout. Both panels have the
// link, so switching it on or off on one of them is enough.
type Link struct {
	Look    bool `json:"look"`
	Devices bool `json:"devices"`
}

// Node is a paired panel.
type Node struct {
	ID     string
	Name   string
	Online bool
}

// Parts is what one panel tells another about an account's page. Look and Devices are nil when they
// are not part of the exchange.
type Parts struct {
	Widgets []Widget `json:"widgets"`
	Devices []Device `json:"devices,omitempty"`
	Look    *Look    `json:"look,omitempty"`
	Changed Changed  `json:"changed"`
}

// Request is what one panel asks of another. Accounts of the same name are the same person.
//
//	read      the page as it is, both optional parts included
//	link      keep the page the same from now on
//	exchange  both panels take the newer of each part; only while linked
//	copy      take these parts once
//	unlink    stop keeping it the same
type Request struct {
	Op      string `json:"op"`
	Account string `json:"account"`
	Link    Link   `json:"link"`
	Parts   Parts  `json:"parts"`
}

var (
	ErrNoAccount = errors.New("the other panel has no such administrator")
	ErrNotLinked = errors.New("the panels do not keep this page the same")
	ErrOutdated  = errors.New("the other panel is too old for this")
	ErrUnreached = errors.New("the other panel did not answer")
	ErrTooFast   = errors.New("the other panel takes no more for now")
	ErrNoNode    = errors.New("no such paired panel")
	ErrForeign   = errors.New("the other panel sent something this one does not understand")
	ErrClock     = errors.New("the clocks of the two hosts are too far apart")
	ErrDiffers   = errors.New("the pages differ and nobody said which to keep")
)

// syncEvery is how often linked pages are compared; a change made here goes out at once.
const syncEvery = 30 * time.Second

// Sync keeps the pages of accounts the same on paired panels.
type Sync struct {
	Store *Store
	Nodes func() []Node
	// Ask sends a request to a node. It answers with one of the errors above.
	Ask func(ctx context.Context, node string, r Request) (Parts, error)
	// Manager says whether the host has this administrator, by exactly this name.
	Manager func(ctx context.Context, account string) (bool, error)

	kick   chan struct{}
	mu     sync.Mutex
	states map[[2]string]state // by account and node
}

// state is how the last exchange or copy went.
type state struct {
	at  time.Time // of the last good one
	err error
}

// NodeView is a paired panel as the page shows it to one account.
type NodeView struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Online  bool       `json:"online"`
	Auto    bool       `json:"auto"`
	Look    bool       `json:"look"`
	Devices bool       `json:"devices"`
	Problem string     `json:"problem,omitempty"` // a code, see Code
	At      *time.Time `json:"at,omitempty"`      // of the last exchange
}

func NewSync(store *Store, nodes func() []Node, ask func(context.Context, string, Request) (Parts, error), manager func(context.Context, string) (bool, error)) *Sync {
	return &Sync{Store: store, Nodes: nodes, Ask: ask, Manager: manager, kick: make(chan struct{}, 1), states: map[[2]string]state{}}
}

// Code is the short name of a problem for the page.
func Code(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrNoAccount):
		return "noAccount"
	case errors.Is(err, ErrNotLinked):
		return "notLinked"
	case errors.Is(err, ErrOutdated):
		return "outdated"
	case errors.Is(err, ErrDiffers):
		return "differs"
	case errors.Is(err, ErrUnreached):
		return "unreached"
	case errors.Is(err, ErrTooFast):
		return "tooFast"
	case errors.Is(err, ErrNoNode):
		return "notFound"
	case errors.Is(err, ErrClock):
		return "clockAhead"
	case errors.Is(err, ErrForeign):
		return "syncInvalid"
	case errors.Is(err, ErrInvalid):
		return "invalid"
	}
	return "saveFailed"
}

// View lists the paired panels for an account.
func (s *Sync) View(account string) []NodeView {
	links := s.Store.Get(account).Links
	s.mu.Lock()
	defer s.mu.Unlock()
	views := []NodeView{}
	for _, n := range s.Nodes() {
		link, auto := links[n.ID]
		v := NodeView{ID: n.ID, Name: n.Name, Online: n.Online, Auto: auto, Look: link.Look, Devices: link.Devices}
		if st, ok := s.states[[2]string{account, n.ID}]; ok {
			// It may have answered since the panel last looked whether it is there.
			v.Online = v.Online || st.err == nil && time.Since(st.at) < 2*syncEvery
			if auto {
				v.Problem = Code(st.err)
				if !st.at.IsZero() {
					v.At = &st.at
				}
			}
		}
		views = append(views, v)
	}
	return views
}

func (s *Sync) note(account, node string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := [2]string{account, node}
	st := s.states[key]
	if st.err = err; err == nil {
		st.at = time.Now().UTC()
	}
	s.states[key] = st
}

func (s *Sync) node(id string) (Node, bool) {
	nodes := s.Nodes()
	i := slices.IndexFunc(nodes, func(n Node) bool { return n.ID == id })
	if i < 0 {
		return Node{}, false
	}
	return nodes[i], true
}

// Kick exchanges soon instead of at the next turn.
func (s *Sync) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// parts are the parts of a page that belong to a link.
func (p Page) parts(link Link) Parts {
	out := Parts{Widgets: p.Widgets, Changed: Changed{Widgets: p.Changed.Widgets}}
	if link.Look {
		out.Look, out.Changed.Look = p.Look, p.Changed.Look
	}
	if link.Devices {
		out.Devices, out.Changed.Devices = p.Devices, p.Changed.Devices
	}
	return out
}

// check refuses what this panel would not have saved itself.
func (in *Parts) check() error {
	devices, err := cleanDevices(in.Devices)
	if err != nil || !validWidgets(in.Widgets) || in.Look != nil && !in.Look.valid() {
		return ErrForeign
	}
	in.Devices = devices
	latest := time.Now().Add(maxAhead)
	for _, t := range []time.Time{in.Changed.Widgets, in.Changed.Devices, in.Changed.Look} {
		if t.After(latest) { // it would win over every change made here until then
			return ErrClock
		}
	}
	return nil
}

// sameLayout tells the default layout (nil) from an empty page.
func sameLayout(a, b []Widget) bool { return (a == nil) == (b == nil) && slices.Equal(a, b) }

// take replaces the parts that are newer in in, and says whether there were any.
func (p *Page) take(in Parts, link Link, from string) bool {
	changed := false
	now := time.Now().UTC().Truncate(time.Second)
	if in.Changed.Widgets.After(p.Changed.Widgets) {
		if !sameLayout(p.Widgets, in.Widgets) {
			p.Previous = &Former{Widgets: p.Widgets, From: from, At: now}
			p.From = from
		}
		p.Widgets, p.Changed.Widgets, changed = in.Widgets, in.Changed.Widgets, true
	}
	if link.Look && in.Look != nil && in.Changed.Look.After(p.Changed.Look) {
		p.Look, p.Changed.Look, changed = in.Look, in.Changed.Look, true
	}
	if link.Devices && in.Changed.Devices.After(p.Changed.Devices) {
		if !slices.Equal(p.Devices, in.Devices) {
			p.PreviousDevices = &FormerDevices{Devices: p.Devices, From: from, At: now}
		}
		p.Devices, p.Changed.Devices, changed = in.Devices, in.Changed.Devices, true
	}
	return changed
}

// union adds the devices of more that list lacks. The first exchange loses no device this way;
// later ones pass on removals too.
func union(list, more []Device) []Device {
	out := slices.Clone(list)
	for _, d := range more {
		if len(out) < maxDevices && !slices.ContainsFunc(out, func(o Device) bool { return o.MAC == d.MAC }) {
			out = append(out, d)
		}
	}
	return out
}

// chosen is what both pages become when an account picks one of them: its parts, dated after
// everything either panel has.
func chosen(pick, other Parts, link Link) Parts {
	at := after(pick.Changed.Widgets, other.Changed.Widgets, pick.Changed.Look, other.Changed.Look, pick.Changed.Devices, other.Changed.Devices)
	out := Parts{Widgets: pick.Widgets, Changed: Changed{Widgets: at}}
	if look := cmp.Or(pick.Look, other.Look); link.Look && look != nil {
		out.Look, out.Changed.Look = look, at
	}
	if link.Devices {
		out.Devices, out.Changed.Devices = union(pick.Devices, other.Devices), at
	}
	return out
}

func (s *Sync) ask(ctx context.Context, node string, r Request) (Parts, error) {
	answer, err := s.Ask(ctx, node, r)
	if err == nil {
		err = answer.check()
	}
	return answer, err
}

var everything = Link{Look: true, Devices: true}

// Connect keeps the account's page the same on a node from now on. use says whose page both start
// with, "mine" or "theirs"; without it pages that differ are an ErrDiffers, with the other page.
func (s *Sync) Connect(ctx context.Context, account, node string, link Link, use string) (Page, Parts, error) {
	n, ok := s.node(node)
	if !ok {
		return Page{}, Parts{}, ErrNoNode
	}
	if was, ok := s.Store.Get(account).Links[node]; ok {
		s.exchange(ctx, account, n, was) // a change on its way is no difference to ask about
	}
	theirs, err := s.ask(ctx, node, Request{Op: "read", Account: account})
	if err != nil {
		return Page{}, Parts{}, err
	}
	mine := s.Store.Get(account).parts(everything)
	differ := !sameLayout(mine.Widgets, theirs.Widgets) || link.Look && mine.Look != nil && theirs.Look != nil && *mine.Look != *theirs.Look
	if differ && use == "" {
		return Page{}, theirs, ErrDiffers
	}
	both := chosen(mine, theirs, link)
	if use == "theirs" {
		both = chosen(theirs, mine, link)
	}
	if _, err := s.ask(ctx, node, Request{Op: "link", Account: account, Link: link, Parts: both}); err != nil {
		return Page{}, Parts{}, err
	}
	page, err := s.Store.change(account, func(p *Page) bool {
		p.link(node, link)
		p.take(both, link, n.Name)
		return true
	})
	s.note(account, node, err)
	s.Kick() // other panels linked to this one
	return page, Parts{}, err
}

func (p *Page) link(node string, link Link) {
	p.Links = maps.Clone(p.Links)
	if p.Links == nil {
		p.Links = map[string]Link{}
	}
	p.Links[node] = link
}

func (p *Page) unlink(node string) bool {
	if _, ok := p.Links[node]; !ok {
		return false
	}
	p.Links = maps.Clone(p.Links)
	delete(p.Links, node)
	return true
}

// Disconnect stops keeping the page the same. A node that cannot be told finds out when it asks.
func (s *Sync) Disconnect(ctx context.Context, account, node string) (Page, error) {
	page, err := s.Store.change(account, func(p *Page) bool { return p.unlink(node) })
	if err == nil {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if _, err := s.Ask(ctx, node, Request{Op: "unlink", Account: account}); err != nil {
			slog.Info("the node was not told that the overview is no longer synced", "node", node, "error", err)
		}
	}
	return page, err
}

// CopyFrom takes a node's page once.
func (s *Sync) CopyFrom(ctx context.Context, account, node string, link Link) (Page, error) {
	n, ok := s.node(node)
	if !ok {
		return Page{}, ErrNoNode
	}
	theirs, err := s.ask(ctx, node, Request{Op: "read", Account: account})
	if err != nil {
		return Page{}, err
	}
	page, err := s.Store.change(account, func(p *Page) bool { return p.take(chosen(theirs, p.parts(everything), link), link, n.Name) })
	s.note(account, node, err)
	s.Kick()
	return page, err
}

// CopyTo gives a node this page once.
func (s *Sync) CopyTo(ctx context.Context, account, node string, link Link) error {
	if _, ok := s.node(node); !ok {
		return ErrNoNode
	}
	theirs, err := s.ask(ctx, node, Request{Op: "read", Account: account})
	if err != nil {
		return err
	}
	_, err = s.ask(ctx, node, Request{Op: "copy", Account: account, Link: link, Parts: chosen(s.Store.Get(account).parts(everything), theirs, link)})
	s.note(account, node, err)
	return err
}

// Undo brings back what another panel replaced last, see Replaced; linked panels follow.
func (s *Sync) Undo(account string) (Page, error) {
	page, err := s.Store.change(account, func(p *Page) bool {
		last := p.Replaced()
		if last == nil {
			return false
		}
		if last.Layout {
			p.Widgets, p.Previous, p.From, p.Changed.Widgets = p.Previous.Widgets, nil, "", after(p.Changed.Widgets)
		}
		if last.Devices {
			p.Devices, p.PreviousDevices, p.Changed.Devices = p.PreviousDevices.Devices, nil, after(p.Changed.Devices)
		}
		return true
	})
	s.Kick()
	return page, err
}

// Answer serves a request of the paired panel from.
func (s *Sync) Answer(ctx context.Context, from Node, r Request) (Parts, error) {
	if ok, err := s.Manager(ctx, r.Account); err != nil {
		return Parts{}, err
	} else if !ok {
		return Parts{}, ErrNoAccount
	}
	if err := r.Parts.check(); err != nil {
		return Parts{}, err
	}
	link := r.Link
	refused := error(nil)
	news := false
	page, err := s.Store.change(r.Account, func(p *Page) bool {
		switch r.Op {
		case "read":
			link = everything
			return false
		case "link":
			p.link(from.ID, link)
			news = p.take(r.Parts, link, from.Name)
			return true
		case "exchange":
			known, ok := p.Links[from.ID]
			if !ok {
				refused = ErrNotLinked
				return false
			}
			link = known
			news = p.take(r.Parts, link, from.Name)
			return news
		case "copy":
			news = p.take(r.Parts, link, from.Name)
			return news
		case "unlink":
			return p.unlink(from.ID)
		}
		refused = ErrForeign
		return false
	})
	if err = cmp.Or(refused, err); err != nil {
		return Parts{}, err
	}
	if r.Op == "link" || r.Op == "exchange" {
		s.note(r.Account, from.ID, nil)
	}
	if news {
		s.Kick() // panels that are linked to this one but not to each other
	}
	return page.parts(link), nil
}

// Exchange compares an account's page with every panel it is linked to.
func (s *Sync) Exchange(ctx context.Context, account string) {
	links := s.Store.Get(account).Links
	if len(links) == 0 {
		return
	}
	// An account that is gone or no longer an administrator stops syncing; one the system cannot
	// tell about right now waits for the next turn.
	if ok, err := s.Manager(ctx, account); err != nil || !ok {
		return
	}
	var wg sync.WaitGroup
	for _, n := range s.Nodes() {
		if link, ok := links[n.ID]; ok {
			wg.Go(func() { rescue.Do("overview sync", func() { s.exchange(ctx, account, n, link) }) })
		}
	}
	wg.Wait()
}

func (s *Sync) exchange(ctx context.Context, account string, n Node, link Link) {
	answer, err := s.ask(ctx, n.ID, Request{Op: "exchange", Account: account, Parts: s.Store.Get(account).parts(link)})
	news := false
	switch {
	case err == nil:
		_, err = s.Store.change(account, func(p *Page) bool {
			// Switched off here while the node answered: it has no say any more.
			if now, ok := p.Links[n.ID]; !ok || now != link {
				return false
			}
			news = p.take(answer, link, n.Name)
			return news
		})
	case errors.Is(err, ErrNotLinked): // switched off over there
		_, err = s.Store.change(account, func(p *Page) bool { return p.unlink(n.ID) })
	}
	s.note(account, n.ID, err)
	if news {
		s.Kick()
	}
}

// Run exchanges regularly and right after a change, until ctx ends.
func (s *Sync) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.kick:
		case <-time.After(syncEvery):
			s.prune()
		}
		for _, account := range s.Store.linked() {
			s.Exchange(ctx, account)
		}
	}
}

// prune drops links to panels that are no longer paired.
func (s *Sync) prune() {
	for _, account := range s.Store.linked() {
		_, err := s.Store.change(account, func(p *Page) bool {
			gone := false
			for id := range p.Links {
				if _, ok := s.node(id); !ok {
					gone = p.unlink(id) || gone
				}
			}
			return gone
		})
		if err != nil {
			slog.Error("save the overview", "error", err)
		}
	}
}

// linked are the accounts with a link.
func (s *Store) linked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var names []string
	for name, p := range s.accounts {
		if len(p.Links) > 0 {
			names = append(names, name)
		}
	}
	return names
}
