package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"owohost/internal/inventory"
	"owohost/internal/notes"
	"slices"
)

// RegisterNotes must only be called when Secure has a password gate in front of it.
func RegisterNotes(mux *http.ServeMux, machines *inventory.Monitor, memo *notes.Store) {
	mux.HandleFunc("PUT /api/v1/vms/{id}/note", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Text string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		id := r.PathValue("id")
		if !slices.ContainsFunc(machines.Snapshot().Machines, func(m inventory.Machine) bool { return m.ID == id }) {
			reply(w, http.StatusNotFound, map[string]string{"error": "notFound"})
			return
		}
		switch err := memo.Set(id, body.Text); {
		case errors.Is(err, notes.ErrTooLong):
			reply(w, http.StatusBadRequest, map[string]string{"error": "tooLong"})
		case err != nil:
			slog.Error("note save", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
		default:
			reply(w, http.StatusOK, map[string]string{"result": "ok"})
		}
	})
}
