package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"owohost/internal/auth"
	"owohost/internal/journal"
)

// RegisterSettings serves what the settings page needs. Changing the password exists only when one
// is set: the first password is set on the host with `owohost passwd`, never from the network.
// save writes the new hash to disk.
func RegisterSettings(mux *http.ServeMux, gate *auth.Gate, terminal bool, save func(encoded string) error, record *journal.Journal) {
	mux.HandleFunc("GET /api/v1/settings", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "passwordSet": gate != nil, "terminal": terminal, "minPassword": auth.MinPassword})
	})
	if gate == nil {
		return
	}
	// Entering the password again unlocks the terminal, connections and keys for a few minutes.
	mux.HandleFunc("POST /api/v1/elevate", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Password string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		err := gate.Elevate(sessionToken(r), clientAddress(r), body.Password)
		if err == nil {
			reply(w, http.StatusOK, map[string]any{"result": "ok", "seconds": int(auth.ElevatedTTL.Seconds())})
			return
		}
		status, code := http.StatusInternalServerError, "invalid"
		switch {
		case errors.Is(err, auth.ErrWrongPassword):
			status, code = http.StatusForbidden, "wrongPassword"
		case errors.Is(err, auth.ErrLocked):
			status, code = http.StatusTooManyRequests, "locked"
		case errors.Is(err, auth.ErrNoSession):
			status, code = http.StatusUnauthorized, "loginRequired"
		default:
			slog.Error("elevate", "error", err)
		}
		// Failed attempts are recorded like failed logins; they guess the same password.
		record.Add(journal.Entry{Client: clientAddress(r), Kind: "login", Action: "elevate", Result: code})
		reply(w, status, map[string]string{"error": code})
	})
	mux.HandleFunc("POST /api/v1/settings/password", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Current, New string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		err := gate.ChangePassword(sessionToken(r), clientAddress(r), body.Current, body.New, save)
		status, code := http.StatusOK, "ok"
		switch {
		case err == nil:
		case errors.Is(err, auth.ErrWrongPassword):
			status, code = http.StatusForbidden, "wrongPassword"
		case errors.Is(err, auth.ErrLocked):
			status, code = http.StatusTooManyRequests, "locked"
		case errors.Is(err, auth.ErrShortPassword):
			status, code = http.StatusBadRequest, "tooShort"
		case errors.Is(err, auth.ErrSamePassword):
			status, code = http.StatusBadRequest, "samePassword"
		case errors.Is(err, auth.ErrNoSession):
			status, code = http.StatusUnauthorized, "loginRequired"
		default:
			slog.Error("change password", "error", err)
			status, code = http.StatusInternalServerError, "saveFailed"
		}
		record.Add(journal.Entry{Client: clientAddress(r), Kind: "settings", Action: "password", Result: code})
		if err != nil {
			reply(w, status, map[string]string{"error": code})
			return
		}
		slog.Info("password changed", "client", clientAddress(r))
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})
}
