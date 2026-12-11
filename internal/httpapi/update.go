package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"owovm/internal/journal"
	"owovm/internal/update"
	"time"
)

var updateStatus = map[error]int{
	update.ErrBlocked: http.StatusConflict,
	update.ErrStale:   http.StatusConflict,
	update.ErrBusy:    http.StatusConflict,
}

// RegisterUpdate serves the update status to everyone allowed to read. Installing is
// registered only when canInstall is true, which main sets only behind a password.
// restart is called after a successful in-place update, once the reply has been sent.
func RegisterUpdate(mux *http.ServeMux, u *update.Updater, canInstall bool, record *journal.Journal, restart func()) {
	mux.HandleFunc("GET /api/v1/update", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, u.Status())
	})
	mux.HandleFunc("POST /api/v1/update/check", func(w http.ResponseWriter, r *http.Request) {
		if err := u.CheckNow(r.Context()); err != nil {
			slog.Warn("update check", "client", clientAddress(r), "error", err)
		}
		reply(w, http.StatusOK, u.Status())
	})
	if !canInstall {
		return
	}
	mux.HandleFunc("POST /api/v1/update/install", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Version string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil || body.Version == "" {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		// A closed tab must not leave a download half done.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
		defer cancel()
		replaced, err := u.Install(ctx, body.Version)
		result := "ok"
		var code update.Error
		if err != nil {
			if !errors.As(err, &code) {
				slog.Error("update install", "error", err)
				code = "failed"
			}
			result = string(code)
		}
		slog.Info("update", "client", clientAddress(r), "version", body.Version, "result", result)
		record.Add(journal.Entry{Client: clientAddress(r), Kind: "update", VM: body.Version, Action: "install", Result: result})
		if err != nil {
			status, known := updateStatus[code]
			if !known {
				status = http.StatusBadGateway
			}
			reply(w, status, map[string]string{"error": result})
			return
		}
		if replaced {
			reply(w, http.StatusOK, map[string]string{"result": "installed"})
			go restart()
			return
		}
		// A root-owned systemd unit finishes the job without a password; otherwise the
		// administrator runs one command.
		if u.AutoApplies() {
			reply(w, http.StatusOK, map[string]string{"result": "applying"})
			return
		}
		reply(w, http.StatusOK, map[string]string{"result": "staged"})
	})
}
