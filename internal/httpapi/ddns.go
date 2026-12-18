package httpapi

import (
	"net/http"
	"owohost/internal/auth"
	"owohost/internal/ddns"
	"owohost/internal/journal"
	"strconv"
)

// RegisterDDNS serves dynamic DNS. It holds a credential and changes public records, so main
// registers it only behind a password, and changes ask for it again.
func RegisterDDNS(mux *http.ServeMux, gate *auth.Gate, s *ddns.Service, record *journal.Journal) {
	view := func(w http.ResponseWriter) {
		reply(w, http.StatusOK, struct {
			SchemaVersion int `json:"schemaVersion"`
			ddns.View
		}{1, s.View()})
	}
	// done records a change and answers with the page's state, or with why it failed.
	done := func(w http.ResponseWriter, r *http.Request, action, target, detail string, err error) {
		result := "ok"
		if err != nil {
			result = ddns.AsError(err).Code
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "ddns", VM: target, Action: action, Detail: detail, Result: result})
		if err != nil {
			ddnsFailed(w, err)
			return
		}
		view(w)
	}
	mux.HandleFunc("GET /api/v1/ddns", func(w http.ResponseWriter, r *http.Request) { view(w) })
	mux.HandleFunc("POST /api/v1/ddns/check", func(w http.ResponseWriter, r *http.Request) {
		s.Check(r.Context())
		view(w)
	})
	mux.HandleFunc("GET /api/v1/ddns/zones", func(w http.ResponseWriter, r *http.Request) {
		zones, err := s.Zones(r.Context())
		if err != nil {
			ddnsFailed(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "zones": zones})
	})
	mux.HandleFunc("GET /api/v1/ddns/zones/{id}/records", func(w http.ResponseWriter, r *http.Request) {
		records, err := s.ZoneRecords(r.Context(), r.PathValue("id"))
		if err != nil {
			ddnsFailed(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "records": records})
	})
	mux.HandleFunc("PUT /api/v1/ddns/token", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Token string }
		if elevated(gate, w, r) && decode(w, r, 4<<10, &body) {
			done(w, r, "token", "", "", s.SetToken(r.Context(), body.Token))
		}
	})
	mux.HandleFunc("DELETE /api/v1/ddns/token", func(w http.ResponseWriter, r *http.Request) {
		if elevated(gate, w, r) {
			done(w, r, "forgetToken", "", "", s.ForgetToken())
		}
	})
	mux.HandleFunc("PUT /api/v1/ddns/interval", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Minutes int }
		if elevated(gate, w, r) && decode(w, r, 4<<10, &body) {
			done(w, r, "interval", "", strconv.Itoa(body.Minutes), s.SetInterval(body.Minutes))
		}
	})
	mux.HandleFunc("POST /api/v1/ddns/records", func(w http.ResponseWriter, r *http.Request) {
		var body ddns.NewBinding
		if elevated(gate, w, r) && decode(w, r, 4<<10, &body) {
			b, err := s.Add(r.Context(), body)
			done(w, r, "add", bindingName(b), b.IP, err)
		}
	})
	mux.HandleFunc("PUT /api/v1/ddns/records/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Enabled *bool }
		if !elevated(gate, w, r) || !decode(w, r, 4<<10, &body) {
			return
		}
		if body.Enabled == nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": ddns.CodeInvalid})
			return
		}
		action := "disable"
		if *body.Enabled {
			action = "enable"
		}
		b, err := s.Enable(r.PathValue("id"), *body.Enabled)
		done(w, r, action, bindingName(b), "", err)
	})
	mux.HandleFunc("DELETE /api/v1/ddns/records/{id}", func(w http.ResponseWriter, r *http.Request) {
		if elevated(gate, w, r) {
			b, err := s.Remove(r.PathValue("id"))
			done(w, r, "delete", bindingName(b), "", err)
		}
	})
}

func bindingName(b ddns.Binding) string {
	if b.Name == "" {
		return ""
	}
	return b.Name + " (" + b.Type + ")"
}

// DDNSReport writes what the regular checks did into the journal; no client asked for it.
func DDNSReport(record *journal.Journal) func(ddns.Change) {
	return func(c ddns.Change) {
		e := journal.Entry{Kind: "ddns", VM: bindingName(c.Binding), Action: "update", Result: "ok"}
		if c.Code != "" {
			e.Result = c.Code
		} else if c.From == "" {
			e.Detail = c.Binding.IP
		} else {
			e.Detail = c.From + " → " + c.Binding.IP
		}
		record.Add(e)
	}
}

func ddnsFailed(w http.ResponseWriter, err error) {
	e := ddns.AsError(err)
	status := http.StatusBadGateway
	switch e.Code {
	case ddns.CodeInvalid, ddns.CodeName, ddns.CodeZone, ddns.CodeTokenFormat:
		status = http.StatusBadRequest
	case ddns.CodeNotFound:
		status = http.StatusNotFound
	case ddns.CodeNoToken, ddns.CodeRecordExists, ddns.CodeMultiple, ddns.CodeDuplicate, ddns.CodeTooMany:
		status = http.StatusConflict
	case ddns.CodeSaveFailed:
		status = http.StatusInternalServerError
	}
	reply(w, status, map[string]string{"error": e.Code, "detail": e.Detail})
}
