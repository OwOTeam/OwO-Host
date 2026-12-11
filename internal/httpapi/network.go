package httpapi

import (
	"encoding/json"
	"net/http"
	"owovm/internal/inventory"
	"owovm/internal/vmware"
)

func RegisterNetwork(mux *http.ServeMux, machines *inventory.Monitor, client *vmware.Client) {
	mux.HandleFunc("GET /api/v1/vms/{id}/network", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if client == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			json.NewEncoder(w).Encode(map[string]string{"error": "unconfigured"})
			return
		}
		id := r.PathValue("id")
		for _, machine := range machines.Snapshot().Machines {
			if machine.ID == id {
				json.NewEncoder(w).Encode(client.Network(r.Context(), id))
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]string{"error": "notFound"})
	})
}
