package httpapi

import (
	"net/http"
	"owohost/internal/journal"
	"strconv"
)

// RegisterOperations serves the journal, newest first. vm limits it to one machine.
func RegisterOperations(mux *http.ServeMux, record *journal.Journal) {
	mux.HandleFunc("GET /api/v1/operations", func(w http.ResponseWriter, r *http.Request) {
		limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
		if err != nil || limit < 1 || limit > 500 {
			limit = 100
		}
		reply(w, http.StatusOK, map[string]any{
			"schemaVersion": 1,
			"entries":       record.Recent(r.URL.Query().Get("vm"), limit),
		})
	})
}
