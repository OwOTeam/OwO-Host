package httpapi

import (
	"encoding/json"
	"net/http"
	"owohost/internal/access"
	"owohost/internal/groups"
	"owohost/internal/inventory"
	"owohost/internal/notes"
	"owohost/internal/power"
	"time"
)

type row struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Power   string `json:"power"`
	CPU     *int   `json:"cpu"`
	Memory  *int   `json:"memoryMiB"`
	Partial bool   `json:"partial"`
	Note    string `json:"note"`
	Group   string `json:"group"` // the folder the panel lists it in, "" for none

	Protected bool `json:"protected"`
}

// Register serves the inventory with the folders it is sorted into. operations is nil when this server cannot change power states.
func Register(mux *http.ServeMux, m *inventory.Monitor, operations *power.Service, memo *notes.Store, folders *groups.Store) {
	mux.HandleFunc("GET /api/v1/inventory", func(w http.ResponseWriter, r *http.Request) {
		s := m.Snapshot()
		rows := make([]row, 0, len(s.Machines))
		for _, v := range s.Machines {
			protected := operations != nil && operations.ProtectedMachine(v)
			rows = append(rows, row{v.ID, v.Name, v.Path, v.Power, v.CPU, v.Memory, v.Partial, memo.Get(v.ID), folders.Of(v.ID), protected})
		}
		var updated *time.Time
		if !s.Updated.IsZero() {
			updated = &s.Updated
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]any{"schemaVersion": 1, "updatedAt": updated, "vms": rows, "groups": folders.List(), "status": s.Status, "source": s.Source, "canOperate": operations != nil && may(r, access.VMs, access.Operate), "canNote": may(r, access.VMs, access.Operate)})
	})
}
