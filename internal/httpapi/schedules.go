package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"owohost/internal/auth"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/power"
	"owohost/internal/schedule"
)

// Schedules serves the scheduled power tasks and Wake-on-LAN.
type Schedules struct {
	Gate       *auth.Gate
	Store      *schedule.Store
	Machines   *inventory.Monitor
	Operations *power.Service // nil without a VMware source
	Record     *journal.Journal
	Wake       func(mac string) error
}

// How long a task waits for the first look at the machines after the panel started.
var firstReading, firstReadingStep = time.Minute, time.Second

// Run carries out one task for the store, and journals it as the scheduler's.
func (s *Schedules) Run(ctx context.Context, t schedule.Task) string {
	code := ""
	entry := journal.Entry{User: "schedule", Kind: "power", Action: t.Action, Detail: t.Name}
	switch t.Kind {
	case "wol":
		entry.Kind, entry.Action, entry.VM = "wol", "wake", t.MAC
		if err := s.Wake(t.MAC); err != nil {
			slog.Warn("wake-on-lan", "mac", t.MAC, "error", err)
			code = "wakeFailed"
		}
	case "vm":
		entry.VMID, entry.VM = t.VMID, t.VMName
		if s.Operations == nil {
			code = "unsupported"
			break
		}
		m, ok := s.machine(t.VMID)
		for waited := time.Duration(0); !ok && s.unread() && waited < firstReading && ctx.Err() == nil; waited += firstReadingStep {
			select {
			case <-ctx.Done():
			case <-time.After(firstReadingStep):
			}
			m, ok = s.machine(t.VMID)
		}
		switch {
		case ok:
			code = s.Operations.Do(ctx, m, t.Action, t.VMName)
		case s.unread():
			code = "offline"
		default:
			code = "notFound"
		}
	}
	entry.Result = code
	if code == "" {
		entry.Result = "ok"
	}
	s.Record.Add(entry)
	return code
}

// unread is true until the machines have been read once: a task that is due as the host starts comes
// before vmrest answers.
func (s *Schedules) unread() bool { return s.Machines.Snapshot().Updated.IsZero() }

func (s *Schedules) machine(id string) (inventory.Machine, bool) {
	list := s.Machines.Snapshot().Machines
	i := slices.IndexFunc(list, func(m inventory.Machine) bool { return m.ID == id })
	if i < 0 {
		return inventory.Machine{}, false
	}
	return list[i], true
}

func (s *Schedules) task(id string) (schedule.Task, bool) {
	list := s.Store.List()
	i := slices.IndexFunc(list, func(t schedule.Task) bool { return t.ID == id })
	if i < 0 {
		return schedule.Task{}, false
	}
	return list[i], true
}

func RegisterSchedules(mux *http.ServeMux, s *Schedules) {
	mux.HandleFunc("GET /api/v1/schedules", func(w http.ResponseWriter, r *http.Request) {
		// Times carry the host's offset: tasks run by its clock, wherever the browser is.
		tasks, now, next := s.Store.List(), s.Store.Now(), map[string]time.Time{}
		for _, t := range tasks {
			if at := t.Next(now); at != nil {
				next[t.ID] = *at
			}
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "tasks": tasks, "now": now, "next": next})
	})
	put := func(w http.ResponseWriter, r *http.Request, id string) {
		var body struct {
			schedule.Task
			Confirm string `json:"confirm"`
		}
		if !elevated(s.Gate, w, r) || !decode(w, r, 4<<10, &body) {
			return
		}
		t := body.Task
		t.ID = id
		if t.Kind == "vm" {
			m, ok := s.machine(t.VMID)
			// Pausing needs no machine: without Workstation, or once it is deleted, there is none.
			if old, found := s.task(id); !ok && found && !t.Enabled {
				old.Enabled = false
				saved, err := s.Store.Put(old)
				s.done(w, r, "set", saved, err)
				return
			}
			if !ok {
				reply(w, http.StatusNotFound, map[string]string{"error": "notFound"})
				return
			}
			t.VMName = m.Name
			// Starting interrupts nothing; a scheduled stop of a protected machine is confirmed now.
			if t.Action != "on" && s.Operations != nil && s.Operations.ProtectedMachine(m) && body.Confirm != m.Name {
				reply(w, http.StatusBadRequest, map[string]string{"error": "confirmRequired"})
				return
			}
		}
		saved, err := s.Store.Put(t)
		s.done(w, r, "set", saved, err)
	}
	mux.HandleFunc("POST /api/v1/schedules", func(w http.ResponseWriter, r *http.Request) { put(w, r, "") })
	mux.HandleFunc("PUT /api/v1/schedules/{id}", func(w http.ResponseWriter, r *http.Request) { put(w, r, r.PathValue("id")) })
	mux.HandleFunc("DELETE /api/v1/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !elevated(s.Gate, w, r) {
			return
		}
		t, err := s.Store.Delete(r.PathValue("id"))
		s.done(w, r, "delete", t, err)
	})
	mux.HandleFunc("POST /api/v1/schedules/wake", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ MAC string }
		if !elevated(s.Gate, w, r) || !decode(w, r, 1<<10, &body) {
			return
		}
		mac, err := schedule.ParseMAC(body.MAC)
		if err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		result := "ok"
		if err := s.Wake(mac.String()); err != nil {
			slog.Warn("wake-on-lan", "mac", mac, "error", err)
			result = "wakeFailed"
		}
		s.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "wol", VM: mac.String(), Action: "wake", Result: result})
		if result != "ok" {
			reply(w, http.StatusBadGateway, map[string]string{"error": result})
			return
		}
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})
}

func (s *Schedules) done(w http.ResponseWriter, r *http.Request, action string, t schedule.Task, err error) {
	switch {
	case errors.Is(err, schedule.ErrInvalid):
		reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
		return
	case errors.Is(err, schedule.ErrNotFound):
		reply(w, http.StatusNotFound, map[string]string{"error": "notFound"})
		return
	}
	result := "ok"
	if err != nil {
		slog.Error("schedule save", "error", err)
		result = "saveFailed"
	}
	s.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "schedule", Action: action, Detail: t.Name, Result: result})
	if err != nil {
		reply(w, http.StatusInternalServerError, map[string]string{"error": result})
		return
	}
	reply(w, http.StatusOK, t)
}
