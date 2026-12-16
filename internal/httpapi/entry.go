package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"owohost/internal/auth"
	"owohost/internal/entry"
	"owohost/internal/journal"
)

// RegisterEntry reads and changes the login entry. A change signs everybody out: they come back
// through the new entry. The journal says it changed, never what it is.
func RegisterEntry(mux *http.ServeMux, gate *auth.Gate, door *entry.Gate, record *journal.Journal) {
	mux.HandleFunc("GET /api/v1/settings/entry", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "path": door.Path()})
	})
	mux.HandleFunc("PUT /api/v1/settings/entry", func(w http.ResponseWriter, r *http.Request) {
		if !elevated(gate, w, r) {
			return
		}
		var body struct {
			Path string `json:"path"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		err := door.Change(body.Path)
		code := "ok"
		switch {
		case errors.Is(err, entry.ErrInvalid):
			code = "entryInvalid"
		case errors.Is(err, entry.ErrTaken):
			code = "entryTaken"
		case err != nil:
			code = "saveFailed"
			slog.Error("save the login entry", "error", err)
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", Action: "entry", Result: code})
		if err != nil {
			status := http.StatusBadRequest
			if code == "saveFailed" {
				status = http.StatusInternalServerError
			}
			reply(w, status, map[string]string{"error": code})
			return
		}
		gate.LogoutAll()
		slog.Info("login entry changed; everyone signs in again", "user", userName(r))
		setSession(w, r, "", -1)
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "path": door.Path()})
	})
}
