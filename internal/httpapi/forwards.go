package httpapi

import (
	"net/http"
	"owohost/internal/auth"
	"owohost/internal/forward"
	"owohost/internal/journal"
	"owohost/internal/netcfg"
)

// RegisterForwards serves the port forwards. They open this host to other machines, so main
// registers them only behind a password, and changes ask for it again. So does the check: it
// makes this host connect to an address the browser names.
func RegisterForwards(mux *http.ServeMux, gate *auth.Gate, m *forward.Manager, record *journal.Journal) {
	mux.HandleFunc("GET /api/v1/forwards", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, map[string]any{
			"schemaVersion": 1, "addresses": netcfg.Candidates(), "defaultAddress": netcfg.Default(), "forwards": m.List(),
		})
	})
	mux.HandleFunc("POST /api/v1/forwards/check", func(w http.ResponseWriter, r *http.Request) {
		var rule forward.Rule
		if !elevated(gate, w, r) || !decode(w, r, 4<<10, &rule) {
			return
		}
		check, code := m.Check(r.Context(), rule)
		if code != "" {
			reply(w, forwardStatus(code), map[string]string{"error": code})
			return
		}
		reply(w, http.StatusOK, check)
	})
	mux.HandleFunc("POST /api/v1/forwards", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			forward.Rule
			Force bool `json:"force"`
		}
		if !elevated(gate, w, r) || !decode(w, r, 4<<10, &body) {
			return
		}
		rule, check, code := m.Add(r.Context(), body.Rule, body.Force)
		forwardDone(w, r, record, "add", rule, check, code)
	})
	mux.HandleFunc("PUT /api/v1/forwards/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Enabled *bool }
		if !elevated(gate, w, r) || !decode(w, r, 4<<10, &body) {
			return
		}
		if body.Enabled == nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": forward.CodeInvalid})
			return
		}
		action := "disable"
		if *body.Enabled {
			action = "enable"
		}
		rule, check, code := m.Enable(r.PathValue("id"), *body.Enabled)
		forwardDone(w, r, record, action, rule, check, code)
	})
	mux.HandleFunc("DELETE /api/v1/forwards/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !elevated(gate, w, r) {
			return
		}
		rule, code := m.Remove(r.PathValue("id"))
		forwardDone(w, r, record, "delete", rule, forward.Check{}, code)
	})
	mux.HandleFunc("POST /api/v1/forwards/{id}/probe", func(w http.ResponseWriter, r *http.Request) {
		code := m.Probe(r.Context(), r.PathValue("id"))
		if code == forward.CodeNotFound {
			reply(w, http.StatusNotFound, map[string]string{"error": code})
			return
		}
		reply(w, http.StatusOK, map[string]string{"target": code})
	})
}

// forwardDone records a change and answers with the rule, or with why it was not made.
func forwardDone(w http.ResponseWriter, r *http.Request, record *journal.Journal, action string, rule forward.Rule, check forward.Check, code string) {
	// Nothing was attempted for an unknown rule or one that makes no sense.
	if status := forwardStatus(code); code == forward.CodeNotFound || status == http.StatusBadRequest {
		reply(w, status, map[string]string{"error": code})
		return
	}
	result := code
	if result == "" {
		result = "ok"
	}
	record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "forward", VM: rule.String(), Action: action, Detail: rule.Name, Result: result})
	if code != "" {
		reply(w, forwardStatus(code), map[string]any{"error": code, "process": check.Process})
		return
	}
	reply(w, http.StatusOK, rule)
}

func forwardStatus(code string) int {
	switch code {
	case forward.CodeNotFound:
		return http.StatusNotFound
	case forward.CodeSaveFailed:
		return http.StatusInternalServerError
	case forward.CodeInvalid, forward.CodeListenAddress, forward.CodeTargetAddress, forward.CodeOwnAddress:
		return http.StatusBadRequest
	}
	return http.StatusConflict
}
