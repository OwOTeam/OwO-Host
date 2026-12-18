package httpapi

import (
	"net/http"
	"owohost/internal/manual"
)

// RegisterManual serves the command-line manual for the "CLI reference" page.
func RegisterManual(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/cli", func(w http.ResponseWriter, r *http.Request) {
		sections, settings := manual.Localized(requestLang(r))
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "sections": sections, "settings": settings})
	})
}
