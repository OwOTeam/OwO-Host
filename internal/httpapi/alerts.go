package httpapi

import (
	"context"
	"net/http"
	"owohost/internal/alert"
	"time"
)

// RegisterAlerts serves the alert state. Sending a test message is registered only when canTest
// is true, which main sets only behind a password: it makes the server call out to the webhooks.
func RegisterAlerts(mux *http.ServeMux, m *alert.Manager, canTest bool) {
	mux.HandleFunc("GET /api/v1/alerts", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, m.View())
	})
	if !canTest {
		return
	}
	mux.HandleFunc("POST /api/v1/alerts/test", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "results": m.Test(ctx)})
	})
}
