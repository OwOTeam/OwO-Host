package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"owohost/internal/access"
	"owohost/internal/auth"
	"owohost/internal/journal"
)

// Directory lists the accounts of this host that could sign in, and their groups, so the access
// page can offer them. It is optional: without one the page takes names as typed.
type Directory interface {
	Directory(ctx context.Context) (users []auth.Account, groups []string, err error)
}

// RegisterAccess serves the permission groups. Only super users reach it (see permissions), and
// saving asks for their password again: it decides who may use the panel.
func RegisterAccess(mux *http.ServeMux, gate *auth.Gate, store *access.Store, dir Directory, record *journal.Journal) {
	mux.HandleFunc("GET /api/v1/access", func(w http.ResponseWriter, r *http.Request) {
		answer := map[string]any{"schemaVersion": 1, "policy": store.Get(), "users": nil, "groups": nil}
		if dir != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
			defer cancel()
			if users, groups, err := dir.Directory(ctx); err == nil {
				answer["users"], answer["groups"] = users, groups
			} else {
				slog.Warn("read the accounts for the access page", "error", err)
			}
		}
		reply(w, http.StatusOK, answer)
	})
	mux.HandleFunc("PUT /api/v1/access", func(w http.ResponseWriter, r *http.Request) {
		if !elevated(gate, w, r) {
			return
		}
		var next access.Policy
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&next) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		saved, err := store.Save(next)
		result := "ok"
		switch {
		case errors.Is(err, access.ErrInvalid):
			result = "invalid"
		case err != nil:
			result = "saveFailed"
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", VM: "访问控制", Action: "access", Detail: strconv.Itoa(len(next.Groups)) + " 个权限组", Result: result})
		if err != nil {
			status := http.StatusBadRequest
			if result == "saveFailed" {
				status = http.StatusInternalServerError
				slog.Error("save permission groups", "error", err)
			}
			reply(w, status, map[string]string{"error": result, "detail": err.Error()})
			return
		}
		// Whoever lost their place in a group is signed out now, not at the next minute's check.
		gate.Refresh(context.WithoutCancel(r.Context()))
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "policy": saved})
	})
}
