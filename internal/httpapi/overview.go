package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"owohost/internal/overview"
)

// RegisterOverview serves the signed-in account's own overview: its layout and the devices it wakes.
// No account reads or changes another's, so there is no name in the request.
func RegisterOverview(mux *http.ServeMux, store *overview.Store) {
	answer := func(w http.ResponseWriter, p overview.Page, err error) {
		switch {
		case errors.Is(err, overview.ErrInvalid):
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
		case err != nil:
			slog.Error("save the overview", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
		default:
			devices := p.Devices
			if devices == nil {
				devices = []overview.Device{}
			}
			// widgets is null for an account with the default layout.
			reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "widgets": p.Widgets, "devices": devices})
		}
	}
	mux.HandleFunc("GET /api/v1/overview", func(w http.ResponseWriter, r *http.Request) {
		answer(w, store.Get(userName(r)), nil)
	})
	mux.HandleFunc("PUT /api/v1/overview/layout", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Widgets []overview.Widget }
		if !decode(w, r, 8<<10, &body) {
			return
		}
		p, err := store.SetWidgets(userName(r), body.Widgets)
		answer(w, p, err)
	})
	mux.HandleFunc("PUT /api/v1/overview/devices", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Devices []overview.Device }
		if !decode(w, r, 32<<10, &body) {
			return
		}
		p, err := store.SetDevices(userName(r), body.Devices)
		answer(w, p, err)
	})
}
