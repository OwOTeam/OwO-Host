package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"owohost/internal/auth"
	"owohost/internal/journal"
	"owohost/internal/overview"
	"owohost/internal/peer"
)

const peerOverview = peerPrefix + "v1/overview"

// NewOverviewSync keeps overviews the same over the connection paired panels already have.
func NewOverviewSync(store *overview.Store, peers *peer.Store, accounts auth.Verifier) *overview.Sync {
	return overview.NewSync(store,
		func() []overview.Node {
			list, _ := peers.List()
			nodes := make([]overview.Node, 0, len(list))
			for _, p := range list {
				nodes = append(nodes, overview.Node{ID: p.ID, Name: p.Name, Online: p.Online})
			}
			return nodes
		},
		func(ctx context.Context, node string, r overview.Request) (overview.Parts, error) {
			var answer overview.Parts
			err := peers.Ask(ctx, node, peerOverview, r, &answer)
			var refusal *peer.Refusal
			switch {
			case err == nil:
				return answer, nil
			case errors.As(err, &refusal) && refusal.Code == "noAccount":
				return answer, overview.ErrNoAccount
			case errors.As(err, &refusal) && refusal.Code == "notLinked":
				return answer, overview.ErrNotLinked
			case errors.Is(err, peer.ErrTooFast):
				return answer, overview.ErrTooFast
			case errors.As(err, &refusal) && refusal.Code == "clockAhead":
				return answer, overview.ErrClock
			case errors.As(err, &refusal) && refusal.Code == "syncInvalid":
				return answer, overview.ErrForeign
			case errors.As(err, &refusal) && refusal.Status == http.StatusNotFound:
				return answer, overview.ErrOutdated // a panel from before this answers like an empty server
			}
			slog.Info("the node did not take part in the overview sync", "node", node, "error", err)
			return answer, overview.ErrUnreached
		},
		func(ctx context.Context, name string) (bool, error) {
			a, err := accounts.Lookup(ctx, name)
			if errors.Is(err, auth.ErrNoAccount) {
				return false, nil
			}
			return err == nil && a.Super && a.Name == name, err
		})
}

// RegisterOverview serves the signed-in account's own overview: its layout, the devices it wakes and,
// for super users, keeping it the same on paired panels. No account reads or changes another's, so
// there is no name in the request.
func RegisterOverview(mux *http.ServeMux, sync *overview.Sync, peers *peer.Store, record *journal.Journal) {
	store := sync.Store
	fail := func(w http.ResponseWriter, err error, more map[string]any) {
		code := overview.Code(err)
		status := http.StatusConflict
		switch code {
		case "invalid", "syncInvalid":
			status = http.StatusBadRequest
		case "notFound":
			status = http.StatusNotFound
		case "saveFailed":
			slog.Error("save the overview", "error", err)
			status = http.StatusInternalServerError
		}
		body := map[string]any{"error": code}
		for k, v := range more {
			body[k] = v
		}
		reply(w, status, body)
	}
	answer := func(w http.ResponseWriter, r *http.Request, p overview.Page, err error) {
		if err != nil {
			fail(w, err, nil)
			return
		}
		devices := p.Devices
		if devices == nil {
			devices = []overview.Device{}
		}
		// widgets is null for an account with the default layout.
		body := map[string]any{"schemaVersion": 1, "widgets": p.Widgets, "devices": devices}
		if p.From != "" {
			body["from"] = p.From
		}
		if p.Look != nil {
			body["look"], body["lookAt"] = p.Look, p.Changed.Look
		}
		if a, _ := accountOf(r); a.Super {
			if nodes := sync.View(a.Name); len(nodes) > 0 {
				body["nodes"] = nodes
			}
			if last := p.Replaced(); last != nil {
				body["previous"] = last
			}
		}
		reply(w, http.StatusOK, body)
	}
	saved := func(w http.ResponseWriter, r *http.Request, p overview.Page, err error) {
		if err == nil {
			sync.Kick()
		}
		answer(w, r, p, err)
	}
	mux.HandleFunc("GET /api/v1/overview", func(w http.ResponseWriter, r *http.Request) {
		answer(w, r, store.Get(userName(r)), nil)
	})
	mux.HandleFunc("PUT /api/v1/overview/layout", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Widgets []overview.Widget }
		if !decode(w, r, 8<<10, &body) {
			return
		}
		p, err := store.SetWidgets(userName(r), body.Widgets)
		saved(w, r, p, err)
	})
	mux.HandleFunc("PUT /api/v1/overview/devices", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Devices []overview.Device }
		if !decode(w, r, 32<<10, &body) {
			return
		}
		p, err := store.SetDevices(userName(r), body.Devices)
		saved(w, r, p, err)
	})
	mux.HandleFunc("PUT /api/v1/overview/look", func(w http.ResponseWriter, r *http.Request) {
		var body overview.Look
		if !decode(w, r, 4<<10, &body) {
			return
		}
		p, err := store.SetLook(userName(r), body)
		saved(w, r, p, err)
	})

	journaled := func(r *http.Request, node, action string, err error) {
		name := ""
		for _, n := range sync.Nodes() {
			if n.ID == node {
				name = n.Name
			}
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "peer", VM: name, Action: action, Result: resultOf(overview.Code(err))})
	}
	// The page was opened: what changed elsewhere should show at once, if the panels are quick.
	mux.HandleFunc("POST /api/v1/overview/sync", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		sync.Exchange(ctx, userName(r))
		answer(w, r, store.Get(userName(r)), nil)
	})
	mux.HandleFunc("PUT /api/v1/overview/sync/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			overview.Link
			Use string
		}
		if !decode(w, r, 1<<10, &body) {
			return
		}
		if body.Use != "" && body.Use != "mine" && body.Use != "theirs" {
			fail(w, overview.ErrInvalid, nil)
			return
		}
		node := r.PathValue("id")
		page, theirs, err := sync.Connect(r.Context(), userName(r), node, body.Link, body.Use)
		if errors.Is(err, overview.ErrDiffers) { // a question to the user, nothing was done
			mine := store.Get(userName(r))
			fail(w, err, map[string]any{"mineAt": when(mine.Changed.Widgets), "theirsAt": when(theirs.Changed.Widgets)})
			return
		}
		journaled(r, node, "syncOn", err)
		answer(w, r, page, err)
	})
	mux.HandleFunc("DELETE /api/v1/overview/sync/{id}", func(w http.ResponseWriter, r *http.Request) {
		page, err := sync.Disconnect(r.Context(), userName(r), r.PathValue("id"))
		journaled(r, r.PathValue("id"), "syncOff", err)
		answer(w, r, page, err)
	})
	mux.HandleFunc("POST /api/v1/overview/sync/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			overview.Link
			To bool // give the node this page instead of taking the node's
		}
		if !decode(w, r, 1<<10, &body) {
			return
		}
		node, account := r.PathValue("id"), userName(r)
		if body.To {
			err := sync.CopyTo(r.Context(), account, node, body.Link)
			journaled(r, node, "syncTo", err)
			answer(w, r, store.Get(account), err)
			return
		}
		page, err := sync.CopyFrom(r.Context(), account, node, body.Link)
		journaled(r, node, "syncFrom", err)
		answer(w, r, page, err)
	})
	mux.HandleFunc("POST /api/v1/overview/undo", func(w http.ResponseWriter, r *http.Request) {
		page, err := sync.Undo(userName(r))
		answer(w, r, page, err)
	})

	// The other panel's side. Linked panels ask every 30 seconds and after each change.
	requests, changes := peer.NewLimit(60, time.Second/2), noted()
	mux.HandleFunc("POST "+peerOverview, func(w http.ResponseWriter, r *http.Request) {
		p, ok := peerCaller(peers, w, r)
		if !ok {
			return
		}
		if !requests.Take(p.ID, time.Now()) {
			slowDown(w)
			return
		}
		var req overview.Request
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req) != nil {
			fail(w, overview.ErrForeign, nil)
			return
		}
		if req.Op != "read" && req.Op != "exchange" && !changes.Take(p.ID, time.Now()) {
			slowDown(w)
			return
		}
		parts, err := sync.Answer(r.Context(), overview.Node{ID: p.ID, Name: p.Name}, req)
		// The regular exchange is not worth a line; what someone did over there is.
		var action string
		switch req.Op {
		case "link":
			action = "syncOnByPeer"
		case "copy":
			action = "syncByPeer"
		case "unlink":
			action = "syncOffByPeer"
		}
		if action != "" {
			record.Add(journal.Entry{Client: clientAddress(r), User: "peer", Kind: "peer", VM: p.Name, Action: action, Detail: shorten(req.Account, 32), Result: resultOf(overview.Code(err))})
		}
		if err != nil {
			fail(w, err, nil)
			return
		}
		reply(w, http.StatusOK, parts)
	})
}

// when is a time for the page, null when there is none.
func when(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// peerCaller is the paired panel a request comes from. Anyone else gets the answer of an empty server.
func peerCaller(store *peer.Store, w http.ResponseWriter, r *http.Request) (peer.Peer, bool) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	p, ok := store.Caller(token)
	if !ok {
		http.NotFound(w, r)
	}
	return p, ok
}
