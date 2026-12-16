package httpapi

import (
	"net/http"
)

// RegisterSettings serves what the settings page needs to know about the panel itself.
func RegisterSettings(mux *http.ServeMux, terminal bool) {
	mux.HandleFunc("GET /api/v1/settings", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "terminal": terminal})
	})
}
