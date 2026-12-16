package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"owohost/internal/journal"
	"owohost/internal/paneltitle"
)

// titlePath is read without a session: the login page shows the title too.
const titlePath = "/api/v1/title"

// RegisterTitle serves the panel's title and lets a signed-in user change it.
func RegisterTitle(mux *http.ServeMux, store *paneltitle.Store, record *journal.Journal) {
	mux.HandleFunc("GET "+titlePath, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "title": store.Get()})
	})
	mux.HandleFunc("PUT "+titlePath, func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Title string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		title, err := store.Set(body.Title)
		code := "ok"
		switch {
		case errors.Is(err, paneltitle.ErrInvalid):
			code = "invalidTitle"
		case err != nil:
			slog.Error("save the panel title", "error", err)
			code = "saveFailed"
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", Action: "title", Detail: title, Result: code})
		switch code {
		case "ok":
			reply(w, http.StatusOK, map[string]string{"title": title})
		case "invalidTitle":
			reply(w, http.StatusBadRequest, map[string]string{"error": code})
		default:
			reply(w, http.StatusInternalServerError, map[string]string{"error": code})
		}
	})
}
