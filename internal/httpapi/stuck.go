package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/power"
)

// Stuck is the driver's view of a machine that does not finish powering off: see vmware.Client.
type Stuck interface {
	PendingPrompt(ctx context.Context, vmxPath string) string
	EndProcess(vmxPath string) (code string)
}

// How long a machine may take to finish once what held it is gone. Tests shorten it.
var releaseWait, releaseStep = 30 * time.Second, time.Second

// RegisterStuck serves what frees a machine that waits, as it powers off, for an answer nobody can
// give. Releasing restarts vmrest, which drops the question; ending the machine's process is for when
// that did not help. Like RegisterPower it needs a password gate in front of it.
func RegisterStuck(mux *http.ServeMux, machines *inventory.Monitor, driver Stuck, restartVMRest func() bool, operations *power.Service, record *journal.Journal) {
	find := func(id string) (inventory.Machine, bool) {
		list := machines.Snapshot().Machines
		i := slices.IndexFunc(list, func(m inventory.Machine) bool { return m.ID == id })
		if i < 0 {
			return inventory.Machine{}, false
		}
		return list[i], true
	}
	mux.HandleFunc("GET /api/v1/vms/{id}/prompt", func(w http.ResponseWriter, r *http.Request) {
		m, ok := find(r.PathValue("id"))
		if !ok {
			reply(w, http.StatusNotFound, map[string]string{"error": "notFound"})
			return
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "prompt": driver.PendingPrompt(r.Context(), m.Path)})
	})
	mux.HandleFunc("POST /api/v1/vms/{id}/release", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Action, Confirm string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil || body.Action != "release" && body.Action != "end" {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalidAction"})
			return
		}
		m, ok := find(r.PathValue("id"))
		if !ok {
			reply(w, http.StatusNotFound, map[string]string{"error": "notFound"})
			return
		}
		action := "release"
		if body.Action == "end" {
			action = "end"
		}
		// A closed browser tab must not stop the work halfway.
		ctx := context.WithoutCancel(r.Context())
		code, status := "", http.StatusOK
		switch {
		case action == "end" && operations.ProtectedMachine(m) && body.Confirm != m.Name:
			code, status = "confirmRequired", http.StatusBadRequest
		case driver.PendingPrompt(ctx, m.Path) == "":
			code, status = "notStuck", http.StatusConflict
		case action == "release" && !restartVMRest():
			code, status = "vmrestUnmanaged", http.StatusConflict
		case action == "end":
			if code = driver.EndProcess(m.Path); code != "" {
				status = http.StatusBadGateway
			}
		}
		if code == "" {
			for deadline := time.Now().Add(releaseWait); driver.PendingPrompt(ctx, m.Path) != ""; time.Sleep(releaseStep) {
				if time.Now().After(deadline) {
					code, status = "stillStuck", http.StatusConflict
					break
				}
			}
		}
		slog.Info("release", "client", clientAddress(r), "vm", m.Name, "action", action, "result", code)
		result := code
		if result == "" {
			result = "ok"
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "power", VMID: m.ID, VM: m.Name, Action: action, Result: result})
		if code == "" {
			reply(w, status, map[string]string{"result": "ok"})
			return
		}
		reply(w, status, map[string]string{"error": code})
	})
}
