package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"owohost/internal/guide"
)

// RegisterGuide serves the signed-in account's own tier, guide progress and the notices it has put away.
// No account reads or changes another's, so there is no name in the request.
func RegisterGuide(mux *http.ServeMux, store *guide.Store) {
	answer := func(w http.ResponseWriter, p guide.Profile) {
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "tier": p.Tier, "done": p.Done, "ignoreVmware": p.IgnoreVMware, "lookSeen": p.LookSeen})
	}
	mux.HandleFunc("GET /api/v1/guide", func(w http.ResponseWriter, r *http.Request) {
		answer(w, store.Get(userName(r)))
	})
	mux.HandleFunc("PUT /api/v1/guide", func(w http.ResponseWriter, r *http.Request) {
		var c guide.Change
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&c) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		p, err := store.Change(userName(r), c)
		switch {
		case errors.Is(err, guide.ErrInvalid):
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
		case err != nil:
			slog.Error("save the guide's progress", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
		default:
			answer(w, p)
		}
	})
}
