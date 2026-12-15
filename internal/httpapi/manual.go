package httpapi

import (
	"net/http"
	"owohost/internal/manual"
)

// RegisterManual serves the command-line manual for the 命令行手册 page.
func RegisterManual(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/cli", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "sections": manual.Sections, "settings": manual.Settings})
	})
}
