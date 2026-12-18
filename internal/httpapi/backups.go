package httpapi

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"owohost/internal/hostadmin"
	"owohost/internal/journal"
)

// RegisterBackups serves the delete of the panel's backups. Unlike other host changes it asks
// for the password with every delete and does not open the five-minute grace: a deleted backup
// cannot come back. The list itself goes through the helper like the other host pages.
func RegisterBackups(mux *http.ServeMux, a *Admin) {
	mux.HandleFunc("POST /api/v1/backups/delete", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ ID, Password string }
		if !decode(w, r, 4<<10, &body) {
			return
		}
		kind, name, ok := strings.Cut(body.ID, "/")
		if !ok || kind == "" || name == "" || strings.ContainsAny(name, "/\\") || name == ".." {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		if err := a.Gate.Confirm(r.Context(), sessionToken(r), clientAddress(r), body.Password); err != nil {
			status, code := loginFailure(err)
			if code == "wrongPassword" {
				status = http.StatusForbidden // the session itself is fine
			}
			a.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "login", Action: "confirm", Result: code})
			reply(w, status, map[string]string{"error": code})
			return
		}
		// A delete runs to the end even if the browser goes away, so the journal says what happened.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Minute)
		defer cancel()
		status, answer, err := a.client.Do(ctx, http.MethodDelete, "/backups/"+url.PathEscape(kind)+"/"+url.PathEscape(name), nil)
		if err != nil {
			status, answer = http.StatusServiceUnavailable, []byte(`{"error":"`+hostadmin.CodeOff+`"}`)
		}
		a.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "admin", Action: "backupDelete", Detail: body.ID, Result: outcome(status, answer)})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write(answer)
	})
}
