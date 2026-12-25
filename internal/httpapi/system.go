package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"owohost/internal/auth"
	"owohost/internal/entry"
	"owohost/internal/hostadmin"
	"owohost/internal/journal"
	"owohost/internal/netcfg"
	"owohost/internal/vmrestaccount"
	"owohost/internal/vmware"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// System is what the settings page changes about the panel itself: where it listens and which
// vmrest account it uses.
type System struct {
	Gate     *auth.Gate
	Record   *journal.Journal
	Choices  netcfg.Store
	Entry    *entry.Gate
	Helper   *hostadmin.Client // keeps the panel's ports open in the firewall it manages
	Listen   string            // the -listen option
	BasePort int               // the -port option
	// Listening is where the panel listens now; it changes while the panel runs.
	Listening func() Listening
	TLS       bool   // the administrator gave a certificate, so even the loopback serves HTTPS
	Restart   func() // restarts the panel after a change; called once the reply has been sent

	VMRest        *vmware.Client // nil unless the source is vmware
	Account       vmrestaccount.Store
	EnvUser       string
	EnvPass       string
	Program       string      // vmrest executable
	ProgramEnv    []string    // its environment, without the panel's secrets
	RestartVMRest func() bool // makes vmrest read a new account; false when it did not restart

	ports sync.Mutex // one message about the ports at a time, in order
}

// Listening is the addresses the panel answers on, and the ones it should but cannot open yet.
type Listening struct {
	Addresses   []string
	Port        int
	Waiting     []string
	WaitingPort int
}

func (l Listening) String() string {
	return netcfg.Join(l.Addresses) + " :" + strconv.Itoa(l.Port)
}

// ScheduleRevert takes a choice on trial back when its time runs out, then restarts. Until then
// the firewall keeps the port to go back to open too.
func (s *System) ScheduleRevert() {
	c, now := s.Choices.Load(), s.Listening()
	if c == nil || !c.Pending() || c.Base != s.Listen {
		go s.keepOpen(now.Port, now.WaitingPort, s.BasePort) // the helper may be busy, and the panel starts meanwhile
		return
	}
	back := c.RevertPort
	if back == 0 {
		back = s.BasePort
	}
	go s.keepOpen(now.Port, now.WaitingPort, s.BasePort, back)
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
	return elevated(s.Gate, w, r)
}

// restartSoon lets the reply reach the browser before the panel goes away.
func (s *System) restartSoon() {
	time.AfterFunc(time.Second, s.Restart)
}

// keepOpen tells the helper which ports the panel needs. The -port one is always among them: the panel
// goes back to it when the chosen address disappears. Without the helper, or on a firewall the
// panel does not manage, there is nothing to open.
func (s *System) keepOpen(needed ...int) {
	s.ports.Lock()
	defer s.ports.Unlock()
	var ports []int
	for _, p := range needed {
		if !slices.Contains(ports, p) {
			ports = append(ports, p)
		}
	}
	body, _ := json.Marshal(map[string][]int{"ports": ports})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if status, answer, err := s.Helper.Do(ctx, http.MethodPut, "/firewall/panel-ports", body); err == nil && status != http.StatusOK && status != http.StatusNotFound {
		slog.Warn("keep the panel's ports open", "ports", ports, "status", status, "answer", string(answer))
	}
}

// url is where a browser reaches the panel at the first of addresses, through the login entry. One
// LAN address among them makes all of them HTTPS.
func (s *System) url(addresses []string, port int) string {
	scheme := "http"
	if s.TLS || !all(addresses, func(a string) bool { return net.ParseIP(a).IsLoopback() }) {
		scheme = "https"
	}
	u := scheme + "://" + net.JoinHostPort(addresses[0], strconv.Itoa(port))
	if p := s.Entry.Path(); p != "" {
		u += "/" + p
	}
	return u
}

// all reports whether every item passes ok.
func all(items []string, ok func(string) bool) bool {
	return !slices.ContainsFunc(items, func(i string) bool { return !ok(i) })
}

// MinPort is the lowest port the settings page offers: below it needs root.
const MinPort = 1024

func RegisterSystem(mux *http.ServeMux, s *System) {
	s.registerListen(mux)
	s.registerVMRest(mux)
}

func (s *System) registerListen(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/settings/listen", func(w http.ResponseWriter, r *http.Request) {
		now := s.Listening()
		answer := map[string]any{"schemaVersion": 1, "current": now.Addresses, "port": now.Port, "waiting": now.Waiting, "options": netcfg.Candidates(), "max": netcfg.MaxAddresses, "pending": nil}
		if c := s.Choices.Load(); c != nil && c.Pending() && c.Base == s.Listen {
			answer["pending"] = map[string]any{"seconds": max(0, int(time.Until(c.ConfirmBy)/time.Second))}
		}
		reply(w, http.StatusOK, answer)
	})
	mux.HandleFunc("POST /api/v1/settings/listen", func(w http.ResponseWriter, r *http.Request) {
		if !s.elevated(w, r) {
			return
		}
		var body struct {
			Addresses []string
			Port      int
		}
		if !decode(w, r, 4<<10, &body) {
			return
		}
		address := netcfg.Join(netcfg.Split(strings.Join(body.Addresses, ",")))
		now := s.Listening()
		if address == "" {
			address = netcfg.Join(now.Addresses)
		}
		if body.Port == 0 {
			body.Port = now.Port
		}
		// Each address must be one the page offers, or one the panel already listens on.
		current, candidates := now.Addresses, netcfg.Candidates()
		offered := func(a string) bool {
			return netcfg.Allowed(a) && (slices.Contains(current, a) || slices.ContainsFunc(candidates, func(c netcfg.Address) bool { return c.IP == a }))
		}
		if netcfg.Check(address) != nil || !all(netcfg.Split(address), offered) {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		// The panel runs as an ordinary user, which may not open the low ports.
		if body.Port != now.Port && (body.Port < MinPort || body.Port > 65535) {
			reply(w, http.StatusBadRequest, map[string]string{"error": "port"})
			return
		}
		if address == netcfg.Join(current) && body.Port == now.Port && len(now.Waiting) == 0 {
			reply(w, http.StatusConflict, map[string]string{"error": "unchanged"})
			return
		}
		// Make sure the addresses and port are free before giving up the current ones. The ones
		// the panel holds now are free once it restarts.
		for _, a := range netcfg.Split(address) {
			if slices.Contains(current, a) && body.Port == now.Port {
				continue
			}
			probe, err := net.Listen("tcp", net.JoinHostPort(a, strconv.Itoa(body.Port)))
			if err != nil {
				slog.Warn("listen address", "address", a, "port", body.Port, "error", err)
				reply(w, http.StatusConflict, map[string]string{"error": "unavailable"})
				return
			}
			probe.Close()
		}
		port := body.Port
		if port == s.BasePort {
			port = 0 // the command line's own port
		}
		if _, err := s.Choices.Try(address, port, s.Listen, s.BasePort, time.Now()); err != nil {
			slog.Error("save listen address", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
			return
		}
		where := address + " :" + strconv.Itoa(body.Port)
		s.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", Action: "listen", Detail: where, Result: "trying"})
		s.keepOpen(now.Port, body.Port)
		reply(w, http.StatusOK, map[string]any{"url": s.url(netcfg.Split(address), body.Port), "seconds": int(netcfg.ConfirmWithin / time.Second)})
		s.restartSoon()
	})
	// A request that gets here after the restart came in on the new address, which is the proof that
	// it works. Before it, or while the panel makes do with another address, it proves nothing.
	mux.HandleFunc("POST /api/v1/settings/listen/confirm", func(w http.ResponseWriter, r *http.Request) {
		if !s.onTrial() {
			reply(w, http.StatusConflict, map[string]string{"error": "notYet"})
			return
		}
		if err := s.Choices.Confirm(); err != nil {
			slog.Error("confirm listen address", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
			return
		}
		s.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", Action: "listen", Detail: s.Listening().String(), Result: "ok"})
		s.keepOpen(s.Listening().Port, s.BasePort)
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})
	mux.HandleFunc("POST /api/v1/settings/listen/revert", func(w http.ResponseWriter, r *http.Request) {
		if c := s.Choices.Load(); c == nil || !c.Pending() { // over already: a restart would sign everyone out for nothing
			reply(w, http.StatusOK, map[string]string{"result": "ok"})
			return
		}
		if err := s.Choices.Revert(); err != nil {
			slog.Error("revert listen address", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "saveFailed"})
			return
		}
		s.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", Action: "listen", Detail: s.Listening().String(), Result: "reverted"})
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
		s.restartSoon()
	})
}

// onTrial says whether the panel listens on the chosen addresses and port, and nowhere else.
func (s *System) onTrial() bool {
	address, port := s.Choices.Effective(s.Listen, s.BasePort, time.Now())
	chosen, now := netcfg.Split(address), s.Listening()
	return now.Port == port && len(now.Addresses) > 0 && !slices.ContainsFunc(now.Addresses, func(a string) bool { return !slices.Contains(chosen, a) })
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
			s.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", Action: "vmrest", Detail: body.Action, Result: result})
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 40*time.Second)
		defer cancel()
		restarted := false
		if body.Action == "create" {
			if vmrestaccount.Exists() && !body.Overwrite {
				reply(w, http.StatusConflict, map[string]string{"error": "exists"})
				return
			}
			err := vmrestaccount.Create(ctx, []string{s.Program}, s.ProgramEnv, body.Username, body.Password)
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
			restarted = s.RestartVMRest()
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
