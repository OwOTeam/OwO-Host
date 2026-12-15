package httpapi

import (
	"log/slog"
	"net/http"
	"owohost/internal/diskhealth"
	"owohost/internal/host"
)

// RegisterHealth serves the drives' own health reports and the busiest processes. machines names
// the VM each process runs.
func RegisterHealth(mux *http.ServeMux, drives *diskhealth.Monitor, machines func() map[int]string) {
	mux.HandleFunc("GET /api/v1/host/drives", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, struct {
			SchemaVersion int `json:"schemaVersion"`
			diskhealth.View
		}{1, drives.View()})
	})
	var sampler host.ProcessSampler
	type row struct {
		host.Process
		VM string `json:"vm,omitempty"` // the machine's ID
	}
	mux.HandleFunc("GET /api/v1/host/processes", func(w http.ResponseWriter, r *http.Request) {
		list, err := sampler.Top(r.Context())
		if err != nil {
			slog.Warn("processes", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "unavailable"})
			return
		}
		names := machines()
		rows := make([]row, len(list.Processes))
		for i, p := range list.Processes {
			rows[i] = row{p, names[int(p.PID)]}
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "at": list.At, "total": list.Total, "processes": rows})
	})
}
