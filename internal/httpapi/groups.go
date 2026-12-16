package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"owohost/internal/groups"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"slices"
)

// RegisterGroups changes how the list sorts machines into folders. It must only be called when
// Secure has a password gate in front of it.
func RegisterGroups(mux *http.ServeMux, machines *inventory.Monitor, store *groups.Store, record *journal.Journal) {
	done := func(w http.ResponseWriter, r *http.Request, action, target, detail string, err error, body any) {
		status, code := http.StatusOK, "ok"
		switch {
		case errors.Is(err, groups.ErrName):
			status, code = http.StatusBadRequest, "groupName"
		case errors.Is(err, groups.ErrExists):
			status, code = http.StatusConflict, "groupExists"
		case errors.Is(err, groups.ErrTooMany):
			status, code = http.StatusConflict, "groupLimit"
		case errors.Is(err, groups.ErrNotFound):
			status, code = http.StatusNotFound, "notFound"
		case err != nil:
			slog.Error("save groups", "error", err)
			status, code = http.StatusInternalServerError, "saveFailed"
		}
		if err != nil {
			reply(w, status, map[string]string{"error": code})
			return
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "group", VM: target, Action: action, Detail: detail, Result: code})
		reply(w, status, body)
	}
	name := func(id string) string {
		list := store.List()
		if i := slices.IndexFunc(list, func(g groups.Group) bool { return g.ID == id }); i >= 0 {
			return list[i].Name
		}
		return ""
	}
	ok := map[string]string{"result": "ok"}
	mux.HandleFunc("POST /api/v1/groups", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Name string }
		if decode(w, r, 4<<10, &body) {
			g, err := store.Create(body.Name)
			done(w, r, "create", g.Name, "", err, g)
		}
	})
	mux.HandleFunc("PUT /api/v1/groups/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Name string }
		if decode(w, r, 4<<10, &body) {
			before := name(r.PathValue("id"))
			err := store.Rename(r.PathValue("id"), body.Name)
			done(w, r, "rename", before, name(r.PathValue("id")), err, ok)
		}
	})
	mux.HandleFunc("DELETE /api/v1/groups/{id}", func(w http.ResponseWriter, r *http.Request) {
		before := name(r.PathValue("id"))
		done(w, r, "delete", before, "", store.Delete(r.PathValue("id")), ok)
	})
	mux.HandleFunc("PUT /api/v1/vms/{id}/group", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Group string }
		if !decode(w, r, 4<<10, &body) {
			return
		}
		list := machines.Snapshot().Machines
		i := slices.IndexFunc(list, func(m inventory.Machine) bool { return m.ID == r.PathValue("id") })
		if i < 0 {
			reply(w, http.StatusNotFound, map[string]string{"error": "notFound"})
			return
		}
		done(w, r, "move", list[i].Name, name(body.Group), store.Move(list[i].ID, body.Group), ok)
	})
}
