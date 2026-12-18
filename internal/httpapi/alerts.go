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

// RegisterAlerts serves the alert state and sends a test message to the channels.
func RegisterAlerts(mux *http.ServeMux, m *alert.Manager) {
	mux.HandleFunc("GET /api/v1/alerts", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, m.ViewIn(requestLang(r)))
	})
	mux.HandleFunc("POST /api/v1/alerts/test", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		results := m.Test(ctx)
		for i := range results {
			results[i] = results[i].In(requestLang(r))
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "results": results})
	})
}

// RegisterThresholds serves configurable host and per-VM alert thresholds.
func RegisterThresholds(mux *http.ServeMux, store *alert.ThresholdStore, record *journal.Journal) {
	view := func() map[string]any { return map[string]any{"schemaVersion": 1, "thresholds": store.Get()} }
	mux.HandleFunc("GET /api/v1/alerts/thresholds", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, view())
	})
	mux.HandleFunc("PUT /api/v1/alerts/thresholds", func(w http.ResponseWriter, r *http.Request) {
		var next alert.Thresholds
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&next) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		if err := next.Validate(); err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		err := store.Save(next)
		result := "ok"
		if err != nil {
			result = "saveFailed"
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", VM: "thresholds", Action: "thresholds", Result: result})
		if err != nil {
			slog.Error("save alert thresholds", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
			return
		}
		reply(w, http.StatusOK, view())
	})
}

// RegisterNotices serves which one-off events also go to the alert channels.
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
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", VM: "notices", Action: "notices", Result: result})
		if err != nil {
			slog.Error("save notice options", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
			return
		}
		reply(w, http.StatusOK, view())
	})
}
