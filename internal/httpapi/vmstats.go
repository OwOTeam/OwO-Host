package httpapi

import (
	"net/http"
	"owohost/internal/vmstats"
)

// RegisterVMStats serves what each VM uses on the host: the newest sample of all, and five minutes
// of one.
func RegisterVMStats(mux *http.ServeMux, sampler *vmstats.Sampler) {
	mux.HandleFunc("GET /api/v1/vms/usage", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "machines": sampler.Latest()})
	})
	mux.HandleFunc("GET /api/v1/vms/{id}/usage", func(w http.ResponseWriter, r *http.Request) {
		series, ok := sampler.Series(r.PathValue("id"))
		if !ok {
			reply(w, http.StatusNotFound, map[string]string{"error": "notFound"})
			return
		}
		reply(w, http.StatusOK, struct {
			SchemaVersion int `json:"schemaVersion"`
			vmstats.Series
		}{1, series})
	})
}
