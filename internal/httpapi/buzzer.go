package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"owohost/internal/auth"
	"owohost/internal/buzzer"
	"owohost/internal/hostadmin"
	"owohost/internal/journal"
)

// Speaker says whether the host has a PC speaker device, or why that cannot be told.
type Speaker func(ctx context.Context) (bool, string)

// RegisterBuzzer serves the buzzer card on the alerts page. Changes and tests ask for the password
// again and are journaled.
func RegisterBuzzer(mux *http.ServeMux, gate *auth.Gate, b *buzzer.Manager, present Speaker, record *journal.Journal) {
	mux.HandleFunc("GET /api/v1/buzzer", func(w http.ResponseWriter, r *http.Request) {
		ok, code := present(r.Context())
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "present": ok, "error": code, "settings": b.Get(), "presets": buzzer.Presets})
	})
	mux.HandleFunc("PUT /api/v1/buzzer", func(w http.ResponseWriter, r *http.Request) {
		var s buzzer.Settings
		if !elevated(gate, w, r) || !decode(w, r, 4<<10, &s) {
			return
		}
		err := b.Set(s)
		if errors.Is(err, buzzer.ErrInvalid) {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		result := "ok"
		if err != nil {
			slog.Error("buzzer save", "error", err)
			result = "saveFailed"
		}
		detail := "off"
		if s.Enabled {
			detail = s.Level + " " + s.Pattern
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "buzzer", Action: "set", Detail: detail, Result: result})
		if err != nil {
			reply(w, http.StatusInternalServerError, map[string]string{"error": result})
			return
		}
		reply(w, http.StatusOK, b.Get())
	})
	mux.HandleFunc("POST /api/v1/buzzer/test", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Notes []buzzer.Note }
		if !elevated(gate, w, r) || !decode(w, r, 4<<10, &body) {
			return
		}
		err := b.Play(r.Context(), body.Notes)
		code := "ok"
		if e := hostadmin.AsError(err); e != nil {
			code = e.Code
		} else if err != nil {
			code = "failed"
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "buzzer", Action: "test", Result: code})
		if err != nil {
			status := http.StatusBadGateway
			if e := hostadmin.AsError(err); e != nil && e.Status != 0 {
				status = e.Status
			}
			reply(w, status, map[string]string{"error": code})
			return
		}
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})
}

// HelperBuzzer plays and finds the speaker through the privileged helper.
func HelperBuzzer(helper *hostadmin.Client) (buzzer.Player, Speaker) {
	play := func(ctx context.Context, notes []buzzer.Note) error {
		body, _ := json.Marshal(map[string]any{"notes": notes})
		status, data, err := helper.Do(ctx, http.MethodPost, "/buzzer", body)
		if status == http.StatusOK && err == nil {
			return nil
		}
		e := &hostadmin.Error{Status: status}
		if json.Unmarshal(data, e) != nil || e.Code == "" {
			e.Code = "failed"
		}
		return e
	}
	present := func(ctx context.Context) (bool, string) {
		var answer struct{ Present bool }
		if err := helper.Get(ctx, "/buzzer", &answer); err != nil {
			return false, hostadmin.AsError(err).Code
		}
		return answer.Present, ""
	}
	return play, present
}
