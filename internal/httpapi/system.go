package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"owovm/internal/auth"
	"owovm/internal/journal"
	"owovm/internal/netcfg"
	"owovm/internal/vmrestaccount"
	"owovm/internal/vmware"
	"slices"
	"strconv"
	"time"
)

// System is what the settings page changes about the panel itself: where it listens and which
// vmrest account it uses. Both are registered only behind a password.
type System struct {
	Gate    *auth.Gate
	Record  *journal.Journal
	Choices netcfg.Store
	Listen  string // the -listen option
	Address string // where the panel listens now
	Port    int
	TLS     bool   // the administrator gave a certificate, so even the loopback serves HTTPS
	Restart func() // restarts the panel after a change; called once the reply has been sent

	VMRest     *vmware.Client // nil unless the source is vmware
	Account    vmrestaccount.Store
	EnvUser    string
	EnvPass    string
	Program    string   // vmrest executable
	ProgramEnv []string // its environment, without the panel's secrets
}

// ScheduleRevert takes a choice on trial back when its time runs out, then restarts.
func (s *System) ScheduleRevert() {
	c := s.Choices.Load()
	if c == nil || !c.Pending() || c.Base != s.Listen {
		return
	}
	time.AfterFunc(time.Until(c.ConfirmBy), func() {
		if now := s.Choices.Load(); now == nil || !now.Pending() {
			return // confirmed meanwhile
		}
		if err := s.Choices.Revert(); err != nil {
			slog.Error("take back listen address", "error", err)
			return
		}
		slog.Warn("the new listen address was not confirmed; going back")
		s.Record.Add(journal.Entry{Kind: "settings", Action: "listen", Detail: c.Address, Result: "notConfirmed"})
		s.Restart()
	})
}

func (s *System) elevated(w http.ResponseWriter, r *http.Request) bool {
	if s.Gate.Elevated(sessionToken(r)) {
		return true
	}
	reply(w, http.StatusForbidden, map[string]string{"error": "elevationRequired"})
	return false
}

// restartSoon lets the reply reach the browser before the panel goes away.
func (s *System) restartSoon() {
	time.AfterFunc(time.Second, s.Restart)
}

// url is where a browser reaches the panel at address.
func (s *System) url(address string) string {
	scheme := "http"
	if ip := net.ParseIP(address); s.TLS || (ip != nil && !ip.IsLoopback()) {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(address, strconv.Itoa(s.Port))
}

func RegisterSystem(mux *http.ServeMux, s *System) {
	s.registerListen(mux)
	s.registerVMRest(mux)
}

func (s *System) registerListen(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/settings/listen", func(w http.ResponseWriter, r *http.Request) {
		answer := map[string]any{"schemaVersion": 1, "current": s.Address, "options": netcfg.Candidates(), "pending": nil}
		if c := s.Choices.Load(); c != nil && c.Pending() && c.Base == s.Listen {
			answer["pending"] = map[string]any{"seconds": max(0, int(time.Until(c.ConfirmBy)/time.Second))}
		}
		reply(w, http.StatusOK, answer)
	})
	mux.HandleFunc("POST /api/v1/settings/listen", func(w http.ResponseWriter, r *http.Request) {
		if !s.elevated(w, r) {
			return
		}
		var body struct{ Address string }
		if !decode(w, r, 4<<10, &body) {
			return
		}
		offered := slices.ContainsFunc(netcfg.Candidates(), func(a netcfg.Address) bool { return a.IP == body.Address })
		if !netcfg.Allowed(body.Address) || !offered {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		if body.Address == s.Address {
			reply(w, http.StatusConflict, map[string]string{"error": "unchanged"})
			return
		}
		// Make sure the port is free there before giving up the current address.
		probe, err := net.Listen("tcp", net.JoinHostPort(body.Address, strconv.Itoa(s.Port)))
		if err != nil {
			slog.Warn("listen address", "address", body.Address, "error", err)
			reply(w, http.StatusConflict, map[string]string{"error": "unavailable"})
			return
		}
		probe.Close()
		if _, err := s.Choices.Try(body.Address, s.Listen, time.Now()); err != nil {
			slog.Error("save listen address", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
			return
		}
		s.Record.Add(journal.Entry{Client: clientAddress(r), Kind: "settings", Action: "listen", Detail: body.Address, Result: "trying"})
		reply(w, http.StatusOK, map[string]any{"url": s.url(body.Address), "seconds": int(netcfg.ConfirmWithin / time.Second)})
		s.restartSoon()
	})
	// A request that gets here came in on the new address, which is the proof that it works.
	mux.HandleFunc("POST /api/v1/settings/listen/confirm", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Choices.Confirm(); err != nil {
			slog.Error("confirm listen address", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
			return
		}
		s.Record.Add(journal.Entry{Client: clientAddress(r), Kind: "settings", Action: "listen", Detail: s.Address, Result: "ok"})
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})
	mux.HandleFunc("POST /api/v1/settings/listen/revert", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Choices.Revert(); err != nil {
			slog.Error("revert listen address", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
			return
		}
		s.Record.Add(journal.Entry{Client: clientAddress(r), Kind: "settings", Action: "listen", Detail: s.Address, Result: "reverted"})
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
		s.restartSoon()
	})
}

func (s *System) registerVMRest(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/settings/vmrest", func(w http.ResponseWriter, r *http.Request) {
		if s.VMRest == nil {
			reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "available": false})
			return
		}
		user, _ := s.Account.Effective(s.EnvUser, s.EnvPass)
		reply(w, http.StatusOK, map[string]any{
			"schemaVersion": 1, "available": true, "user": user, "local": s.VMRest.Local(),
			"hasAccount": vmrestaccount.Exists(), "status": s.VMRest.Ping(r.Context()),
		})
	})
	// "use" saves an account that already exists; "create" makes one with vmrest -C first.
	mux.HandleFunc("POST /api/v1/settings/vmrest", func(w http.ResponseWriter, r *http.Request) {
		if !s.elevated(w, r) {
			return
		}
		var body struct {
			Action, Username, Password string
			Overwrite                  bool
		}
		if !decode(w, r, 4<<10, &body) {
			return
		}
		if s.VMRest == nil || !s.VMRest.Local() || (body.Action != "use" && body.Action != "create") || body.Username == "" || body.Password == "" || len(body.Password) > 128 {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		record := func(result string) {
			s.Record.Add(journal.Entry{Client: clientAddress(r), Kind: "settings", Action: "vmrest", Detail: body.Action, Result: result})
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 40*time.Second)
		defer cancel()
		restarted := false
		if body.Action == "create" {
			if vmrestaccount.Exists() && !body.Overwrite {
				reply(w, http.StatusConflict, map[string]string{"error": "exists"})
				return
			}
			err := vmrestaccount.Create(ctx, s.Program, s.ProgramEnv, body.Username, body.Password)
			switch {
			case errors.Is(err, vmrestaccount.ErrUsername):
				reply(w, http.StatusBadRequest, map[string]string{"error": "username"})
				return
			case errors.Is(err, vmrestaccount.ErrPassword):
				reply(w, http.StatusBadRequest, map[string]string{"error": "complexity"})
				return
			case err != nil:
				slog.Warn("create vmrest account", "error", err)
				record("failed")
				reply(w, http.StatusBadGateway, map[string]string{"error": "createFailed"})
				return
			}
			restarted = vmrestaccount.Restart()
		}
		if err := s.Account.Save(body.Username, body.Password, s.EnvUser, s.EnvPass); err != nil {
			slog.Error("save vmrest account", "error", err)
			record("saveFailed")
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
			return
		}
		s.VMRest.SetCredentials(body.Username, body.Password)
		// A restarted vmrest needs a few seconds before it answers.
		status := s.VMRest.Ping(ctx)
		for wait := 0; status == "offline" && wait < 12; wait++ {
			time.Sleep(time.Second)
			status = s.VMRest.Ping(ctx)
		}
		result := status
		if result == "" {
			result = "ok"
		}
		record(result)
		reply(w, http.StatusOK, map[string]any{"status": status, "restarted": restarted, "created": body.Action == "create"})
	})
}
