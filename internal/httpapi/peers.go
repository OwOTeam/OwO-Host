package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"owohost/internal/auth"
	"owohost/internal/journal"
	"owohost/internal/peer"
)

// peerPrefix is where panels call each other. Those routes skip the browser's login entry and
// session: a peer proves itself with its token, and pairing with a one-time code.
const peerPrefix = "/peer/"

// RegisterPeers serves both sides: /peer/v1 for other panels, /api/v1/peers for the page.
func RegisterPeers(mux *http.ServeMux, gate *auth.Gate, store *peer.Store, found *peer.Discovery, record *journal.Journal) {
	caller := func(w http.ResponseWriter, r *http.Request) (peer.Peer, bool) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		p, ok := store.Caller(token)
		if !ok {
			http.NotFound(w, r) // like the rest of the panel to a stranger
		}
		return p, ok
	}
	mux.HandleFunc("POST /peer/v1/pair", func(w http.ResponseWriter, r *http.Request) {
		// Without a code waiting there is nothing to pair with: answer like an empty server, so a
		// scan does not learn that a panel is here.
		if active, _ := store.CodeActive(time.Now().UTC()); !active {
			http.NotFound(w, r)
			return
		}
		var req peer.PairRequest
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req) != nil {
			http.NotFound(w, r)
			return
		}
		answer, p, err := store.Accept(time.Now().UTC(), req)
		result := "ok"
		switch {
		case errors.Is(err, peer.ErrCode):
			result = "wrongCode"
		case errors.Is(err, peer.ErrInvalid), errors.Is(err, peer.ErrSelf):
			result = "invalid"
		case err != nil:
			slog.Error("peer save", "error", err)
			result = "saveFailed"
		}
		// Every try is journaled: a run of wrong codes is someone guessing.
		record.Add(journal.Entry{Client: clientAddress(r), User: "peer", Kind: "peer", VM: req.Name, Action: "pairRequest", Detail: req.URL, Result: result})
		if result != "ok" {
			status := http.StatusForbidden
			if result == "saveFailed" {
				status = http.StatusInternalServerError
			}
			http.Error(w, result, status)
			return
		}
		slog.Info("paired", "peer", p.Name, "url", p.URL)
		reply(w, http.StatusOK, answer)
	})
	mux.HandleFunc("GET /peer/v1/status", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := caller(w, r); ok {
			reply(w, http.StatusOK, store.MyStatus())
		}
	})
	mux.HandleFunc("POST /peer/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		p, ok := caller(w, r)
		if !ok {
			return
		}
		var m peer.IncomingMessage
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&m) != nil || store.Receive(time.Now().UTC(), p, m) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: m.From, Kind: "peer", VM: p.Name, Action: "messageIn", Result: "ok"})
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})
	mux.HandleFunc("DELETE /peer/v1/pair", func(w http.ResponseWriter, r *http.Request) {
		p, ok := caller(w, r)
		if !ok {
			return
		}
		store.Forget(p)
		record.Add(journal.Entry{Client: clientAddress(r), User: "peer", Kind: "peer", VM: p.Name, Action: "unpairedByPeer", Result: "ok"})
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})

	// The page.
	mux.HandleFunc("GET /api/v1/peers", func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().UTC()
		peers, messages := store.List()
		active, until := store.CodeActive(now)
		answer := map[string]any{"schemaVersion": 1, "enabled": store.Enabled(), "self": store.Self(), "peers": peers,
			"messages": messages, "unread": store.Unread(), "found": found.Found(now), "codeActive": active}
		if active {
			answer["codeUntil"] = until
		}
		reply(w, http.StatusOK, answer)
	})
	mux.HandleFunc("POST /api/v1/peers/code", func(w http.ResponseWriter, r *http.Request) {
		if !elevated(gate, w, r) {
			return
		}
		if !store.Enabled() {
			reply(w, http.StatusConflict, map[string]string{"error": "peersOff"})
			return
		}
		code, until := store.NewCode(time.Now().UTC())
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "peer", Action: "code", Result: "ok"})
		reply(w, http.StatusOK, map[string]any{"code": code, "until": until})
	})
	mux.HandleFunc("POST /api/v1/peers", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ URL, Code string }
		if !elevated(gate, w, r) || !decode(w, r, 1<<10, &body) {
			return
		}
		if !store.Enabled() {
			reply(w, http.StatusConflict, map[string]string{"error": "peersOff"})
			return
		}
		p, err := store.PairWith(r.Context(), time.Now().UTC(), body.URL, body.Code)
		code := peerCode(err)
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "peer", VM: p.Name, Action: "pair", Detail: body.URL, Result: resultOf(code)})
		if code != "" {
			reply(w, peerStatus(code), map[string]string{"error": code})
			return
		}
		reply(w, http.StatusOK, map[string]string{"name": p.Name})
	})
	mux.HandleFunc("DELETE /api/v1/peers/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !elevated(gate, w, r) {
			return
		}
		p, err := store.Remove(r.Context(), r.PathValue("id"))
		code := peerCode(err)
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "peer", VM: p.Name, Action: "unpair", Result: resultOf(code)})
		if code != "" {
			reply(w, peerStatus(code), map[string]string{"error": code})
			return
		}
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})
	// Trusting another certificate is trusting whoever answers at that address, so it asks for the
	// password every time and takes only the fingerprint the administrator saw.
	mux.HandleFunc("POST /api/v1/peers/{id}/certificate", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Fingerprint, Password string }
		if !decode(w, r, 4<<10, &body) {
			return
		}
		if err := gate.Confirm(r.Context(), sessionToken(r), clientAddress(r), body.Password); err != nil {
			status, code := loginFailure(err)
			if code == "wrongPassword" {
				status = http.StatusForbidden // the session itself is fine
			}
			record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "login", Action: "confirm", Result: code})
			reply(w, status, map[string]string{"error": code})
			return
		}
		p, err := store.AcceptCertificate(r.Context(), time.Now().UTC(), r.PathValue("id"), body.Fingerprint)
		code := peerCode(err)
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "peer", VM: p.Name, Action: "acceptCertificate", Detail: body.Fingerprint, Result: resultOf(code)})
		if code != "" {
			reply(w, peerStatus(code), map[string]string{"error": code})
			return
		}
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})
	mux.HandleFunc("POST /api/v1/peers/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Text string }
		if !decode(w, r, 4<<10, &body) {
			return
		}
		m, err := store.Send(r.Context(), time.Now().UTC(), r.PathValue("id"), userName(r), body.Text)
		code := peerCode(err)
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "peer", VM: m.PeerName, Action: "messageOut", Result: resultOf(code)})
		if code != "" {
			reply(w, peerStatus(code), map[string]string{"error": code})
			return
		}
		reply(w, http.StatusOK, m)
	})
	mux.HandleFunc("POST /api/v1/peers/read", func(w http.ResponseWriter, r *http.Request) {
		store.MarkRead()
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})
}

func peerCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, peer.ErrCode):
		return "wrongCode"
	case errors.Is(err, peer.ErrInvalid):
		return "invalid"
	case errors.Is(err, peer.ErrNotFound):
		return "notFound"
	case errors.Is(err, peer.ErrSelf):
		return "samePanel"
	case errors.Is(err, peer.ErrChanged):
		return "certChanged"
	case errors.Is(err, peer.ErrUnreached):
		slog.Warn("peer unreachable", "error", err)
		return "unreachable"
	case errors.Is(err, peer.ErrRefused):
		slog.Warn("peer refused", "error", err)
		return "refused"
	}
	slog.Error("peer", "error", err)
	return "saveFailed"
}

func resultOf(code string) string {
	if code == "" {
		return "ok"
	}
	return code
}

func peerStatus(code string) int {
	switch code {
	case "invalid", "wrongCode", "samePanel":
		return http.StatusBadRequest
	case "notFound":
		return http.StatusNotFound
	case "certChanged":
		return http.StatusConflict
	case "unreachable", "refused":
		return http.StatusBadGateway
	}
	return http.StatusInternalServerError
}
