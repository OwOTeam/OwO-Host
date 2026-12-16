package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"owohost/internal/alert"
	"owohost/internal/journal"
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

// RegisterNotices serves which one-off events also go to the alert channels. Like the test
// message, turning one on makes the server call out, so main registers it only behind a password.
func RegisterNotices(mux *http.ServeMux, store *alert.NoticeStore, record *journal.Journal) {
	view := func() map[string]any { return map[string]any{"schemaVersion": 1, "options": store.Get()} }
	mux.HandleFunc("GET /api/v1/alerts/notices", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, view())
	})
	mux.HandleFunc("PUT /api/v1/alerts/notices", func(w http.ResponseWriter, r *http.Request) {
		var next alert.NoticeOptions
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&next) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		err := store.Save(next)
		result := "ok"
		if err != nil {
			result = "saveFailed"
		}
		record.Add(journal.Entry{Client: clientAddress(r), Kind: "settings", VM: "告警通知", Action: "notices", Result: result})
		if err != nil {
			slog.Error("save notice options", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
			return
		}
		reply(w, http.StatusOK, view())
	})
}
