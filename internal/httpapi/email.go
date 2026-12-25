package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"owohost/internal/alert"
	"owohost/internal/i18n"
	"owohost/internal/journal"
	"time"
)

// emailView is what the browser sees. The password is never sent back: only whether one is set.
type emailView struct {
	SchemaVersion int           `json:"schemaVersion"`
	Editable      bool          `json:"editable"`
	Settings      emailSettings `json:"settings"`
}

type emailSettings struct {
	Enabled     bool     `json:"enabled"`
	Host        string   `json:"host"`
	Port        int      `json:"port"`
	Security    string   `json:"security"`
	Username    string   `json:"username"`
	PasswordSet bool     `json:"passwordSet"`
	From        string   `json:"from"`
	To          []string `json:"to"`
}

func viewOf(s alert.EmailSettings, editable bool) emailView {
	to := s.To
	if to == nil {
		to = []string{}
	}
	return emailView{1, editable, emailSettings{s.Enabled, s.Host, s.Port, s.Security, s.Username, s.Password != "", s.From, to}}
}

// emailForm is what the settings form sends. Password is empty to leave the stored one alone, which
// works only while the server and account it belongs to stay the same.
type emailForm struct {
	Enabled       bool     `json:"enabled"`
	Host          string   `json:"host"`
	Port          int      `json:"port"`
	Security      string   `json:"security"`
	Username      string   `json:"username"`
	Password      string   `json:"password"`
	ClearPassword bool     `json:"clearPassword"`
	From          string   `json:"from"`
	To            []string `json:"to"`
}

func (f emailForm) settings() alert.EmailSettings {
	return alert.EmailSettings{Enabled: f.Enabled, Host: f.Host, Port: f.Port, Security: f.Security, Username: f.Username, Password: f.Password, From: f.From, To: f.To}
}

func (f emailForm) change() alert.PasswordChange {
	switch {
	case f.ClearPassword:
		return alert.ClearPassword
	case f.Password != "":
		return alert.SetPassword
	}
	return alert.KeepPassword
}

func readForm(w http.ResponseWriter, r *http.Request) (emailForm, bool) {
	var f emailForm
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&f) != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "invalid", "message": i18n.M("The request could not be understood").In(requestLang(r))})
		return f, false
	}
	return f, true
}

func emailCode(err error) string {
	if errors.Is(err, alert.ErrPasswordNeeded) {
		return "passwordNeeded"
	}
	return "invalid"
}

// RegisterEmail serves the mail settings and sends test mail.
func RegisterEmail(mux *http.ServeMux, m *alert.Manager, store *alert.EmailStore, record *journal.Journal) {
	mux.HandleFunc("GET /api/v1/alerts/email", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, viewOf(store.Get(), true))
	})
	mux.HandleFunc("PUT /api/v1/alerts/email", func(w http.ResponseWriter, r *http.Request) {
		form, ok := readForm(w, r)
		if !ok {
			return
		}
		saved, err := store.Save(form.settings(), form.change())
		result := "ok"
		if err != nil {
			result = emailCode(err)
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", VM: "email", Action: "save", Result: result})
		if err != nil {
			slog.Warn("email settings refused", "client", clientAddress(r), "reason", err)
			reply(w, http.StatusBadRequest, map[string]string{"error": result, "message": i18n.Localize(requestLang(r), err)})
			return
		}
		m.SetEmail(saved)
		slog.Info("email settings saved", "client", clientAddress(r), "enabled", saved.Enabled, "host", saved.Host)
		reply(w, http.StatusOK, viewOf(saved, true))
	})
	mux.HandleFunc("POST /api/v1/alerts/email/test", func(w http.ResponseWriter, r *http.Request) {
		form, ok := readForm(w, r)
		if !ok {
			return
		}
		// Test what is on the screen, saved or not. A password left blank means the stored one.
		s, err := store.Resolve(form.settings(), form.change())
		if err != nil {
			record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", VM: "email", Action: "test", Result: emailCode(err)})
			reply(w, http.StatusBadRequest, map[string]any{"schemaVersion": 1, "ok": false, "error": emailCode(err), "message": i18n.Localize(requestLang(r), err)})
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 60*time.Second)
		defer cancel()
		err = m.TestEmail(ctx, s)
		result := "ok"
		if err != nil {
			result = "failed"
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "settings", VM: "email", Action: "test", Result: result})
		switch {
		case err == nil:
			reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "ok": true})
		case errors.Is(err, alert.ErrTooSoon):
			reply(w, http.StatusTooManyRequests, map[string]any{"schemaVersion": 1, "ok": false, "error": "tooSoon", "message": i18n.Localize(requestLang(r), err)})
		default:
			reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "ok": false, "error": "failed", "message": i18n.Localize(requestLang(r), err)})
		}
	})
}
