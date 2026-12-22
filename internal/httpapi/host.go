package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"owohost/internal/host"
	"owohost/internal/monitor"
	"time"
)

func RegisterHost(mux *http.ServeMux, m *monitor.Monitor) {
	registerSnapshot(mux, "/api/v1/host", m.View)
}

func registerSnapshot[T any](mux *http.ServeMux, path string, view func() (T, <-chan struct{})) {
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		s, _ := view()
		json.NewEncoder(w).Encode(s)
	})
	mux.HandleFunc("GET "+path+"/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		rc := http.NewResponseController(w)
		tick := time.NewTicker(recheck)
		defer tick.Stop()
		for {
			snapshot, changed := view()
			data, err := json.Marshal(snapshot)
			if err != nil {
				return
			}
			rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err = fmt.Fprintf(w, "data: %s\n\n", data); err != nil || rc.Flush() != nil {
				return
			}
			rc.SetWriteDeadline(time.Time{})
			for waiting := true; waiting; {
				select {
				case <-r.Context().Done():
					return
				case <-tick.C:
					if !stillAllowed(r) {
						return
					}
				case <-changed:
					waiting = false
				}
			}
		}
	})
}

// RegisterCockpit tells the page where the host's Cockpit console is, if it has one.
func RegisterCockpit(mux *http.ServeMux, cockpit *host.Cockpit) {
	mux.HandleFunc("GET /api/v1/cockpit", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "url": cockpit.URL()})
	})
}
