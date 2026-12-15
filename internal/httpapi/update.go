package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"owohost/internal/journal"
	"owohost/internal/update"
	"sync"
	"time"
)

// restartDelay gives the page time to tell the administrator they will have to sign in again.
var restartDelay = 10 * time.Second

// pendingRestart runs restart once: when the delay ends or when asked to go ahead sooner.
type pendingRestart struct {
	mu    sync.Mutex
	timer *time.Timer
	run   func()
}

func (p *pendingRestart) schedule(restart func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.timer == nil {
		p.run = sync.OnceFunc(restart)
		p.timer = time.AfterFunc(restartDelay, p.run)
	}
}

// now restarts at once; false when no restart is waiting.
func (p *pendingRestart) now() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.timer == nil {
		return false
	}
	p.timer.Stop()
	go p.run()
	return true
}

// checkOutcome tells the page what the button did: "checked", "throttled" or an error code.
type checkOutcome struct {
	Result  string `json:"result"`
	RetryIn int    `json:"retryIn,omitempty"` // seconds, when throttled
}

var updateStatus = map[error]int{
	update.ErrBlocked: http.StatusConflict,
	update.ErrStale:   http.StatusConflict,
	update.ErrBusy:    http.StatusConflict,
}

// RegisterUpdate serves the update status to everyone allowed to read. Installing is
// registered only when canInstall is true, which main sets only behind a password.
// restart is called once, restartDelay after a successful in-place update or sooner when asked.
func RegisterUpdate(mux *http.ServeMux, u *update.Updater, canInstall bool, record *journal.Journal, restart func()) {
	mux.HandleFunc("GET /api/v1/update", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, u.Status())
	})
	mux.HandleFunc("POST /api/v1/update/check", func(w http.ResponseWriter, r *http.Request) {
		wait, err := u.CheckNow(r.Context())
		outcome := checkOutcome{Result: "checked"}
		var code update.Error
		switch {
		case wait > 0:
			outcome = checkOutcome{Result: "throttled", RetryIn: int((wait + time.Second - 1) / time.Second)}
		case errors.As(err, &code):
			outcome.Result = string(code)
		case err != nil:
			outcome.Result = string(update.ErrBadResponse)
		}
		if err != nil {
			slog.Warn("update check", "client", clientAddress(r), "error", err)
		}
		reply(w, http.StatusOK, struct {
			update.Status
			Check checkOutcome `json:"check"`
		}{u.Status(), outcome})
	})
	if !canInstall {
		return
	}
	var pending pendingRestart
	mux.HandleFunc("POST /api/v1/update/restart", func(w http.ResponseWriter, r *http.Request) {
		if !pending.now() {
			reply(w, http.StatusConflict, map[string]string{"error": "nothingPending"})
			return
		}
		reply(w, http.StatusOK, map[string]string{"result": "restarting"})
	})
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
			reply(w, http.StatusOK, map[string]any{"result": "installed", "restartIn": int(restartDelay / time.Second)})
			pending.schedule(restart)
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
