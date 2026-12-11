package httpapi

import (
	"encoding/json"
	"net/http"
	"owovm/internal/vmstats"
)

// RegisterVMStats serves the recent CPU use of one VM.
func RegisterVMStats(mux *http.ServeMux, sampler *vmstats.Sampler) {
	mux.HandleFunc("GET /api/v1/vms/{id}/cpu", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		series, ok := sampler.Series(r.PathValue("id"))
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]string{"error": "notFound"})
			return
		}
		json.NewEncoder(w).Encode(struct {
			SchemaVersion int `json:"schemaVersion"`
			vmstats.Series
		}{1, series})
	})
}
