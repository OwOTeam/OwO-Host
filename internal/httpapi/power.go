package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/power"
	"slices"
)

var powerStatus = map[string]int{
	"":                http.StatusOK,
	"invalidAction":   http.StatusBadRequest,
	"confirmRequired": http.StatusBadRequest,
	"notFound":        http.StatusNotFound,
	"busy":            http.StatusConflict,
	"stateConflict":   http.StatusConflict,
	"noTools":         http.StatusConflict,
	"unsupported":     http.StatusNotImplemented,
}

// RegisterPower must only be called when Secure has a password gate in front of it.
func RegisterPower(mux *http.ServeMux, machines *inventory.Monitor, operations *power.Service, record *journal.Journal) {
	mux.HandleFunc("POST /api/v1/vms/{id}/power", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Action, Confirm string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalidAction"})
			return
		}
		list := machines.Snapshot().Machines
		i := slices.IndexFunc(list, func(m inventory.Machine) bool { return m.ID == r.PathValue("id") })
		if i < 0 {
			reply(w, http.StatusNotFound, map[string]string{"error": "notFound"})
			return
		}
		// A closed browser tab must not abort a power change halfway.
		code := operations.Do(context.WithoutCancel(r.Context()), list[i], body.Action, body.Confirm)
		slog.Info("power", "client", clientAddress(r), "vm", list[i].Name, "action", body.Action, "result", code)
		result := code
		if result == "" {
			result = "ok"
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "power", VMID: list[i].ID, VM: list[i].Name, Action: body.Action, Result: result})
		status, ok := powerStatus[code]
		if !ok {
			status = http.StatusBadGateway
		}
		if code == "" {
			reply(w, status, map[string]string{"result": "ok"})
			return
		}
		reply(w, status, map[string]string{"error": errorCode(code)})
	})
}

// errorCode is what the page gets for an operation's code. "forbidden" is the panel's own word for a
// missing right, so a refusal by vmrest gets another one.
func errorCode(code string) string {
	if code == "forbidden" {
		return "vmrestForbidden"
	}
	return code
}
