package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"owohost/internal/auth"
	"owohost/internal/journal"
	"owohost/internal/places"
)

// RegisterPlaces serves the folders new machines can go to, one per disk. main registers it with
// the other management routes, only behind a password. Choosing a folder is for super users and asks for it again.
func RegisterPlaces(mux *http.ServeMux, gate *auth.Gate, p *places.Places, record *journal.Journal) {
	mux.HandleFunc("GET /api/v1/places", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "places": p.List()})
	})
	mux.HandleFunc("PUT /api/v1/places", func(w http.ResponseWriter, r *http.Request) {
		if !gate.Elevated(sessionToken(r)) {
			reply(w, http.StatusForbidden, map[string]string{"error": "elevationRequired"})
			return
		}
		var body struct{ Volume, Dir string }
		if !decode(w, r, 8<<10, &body) {
			return
		}
		status, code := http.StatusOK, "ok"
		switch err := p.Set(body.Volume, body.Dir); {
		case errors.Is(err, places.ErrNoSuchDisk):
			status, code = http.StatusBadRequest, "noSuchDisk"
		case errors.Is(err, places.ErrOffDisk):
			status, code = http.StatusBadRequest, "offDisk"
		case errors.Is(err, places.ErrReadOnly):
			status, code = http.StatusConflict, "readOnlyDisk"
		case err != nil:
			slog.Error("save machine folder", "error", err)
			status, code = http.StatusInternalServerError, "saveFailed"
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", Action: "places", Detail: body.Volume + " → " + body.Dir, Result: code})
		if status != http.StatusOK {
			reply(w, status, map[string]string{"error": code})
			return
		}
		reply(w, status, map[string]string{"result": "ok"})
	})
}
