package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"owohost/internal/auth"
	"owohost/internal/journal"
	"owohost/internal/rgb"
)

// RegisterRGB serves the experimental lighting page. Changes ask for the password again and are
// journaled like other changes to the host.
func RegisterRGB(mux *http.ServeMux, gate *auth.Gate, lights *rgb.Manager, record *journal.Journal) {
	mux.HandleFunc("GET /api/v1/rgb", func(w http.ResponseWriter, r *http.Request) {
		devices, code := lights.List(r.Context())
		reply(w, http.StatusOK, map[string]any{
			"schemaVersion": 1, "available": code == "", "error": code, "devices": devices, "tested": rgb.Tested, "alert": lights.Alert(),
		})
	})
	mux.HandleFunc("PUT /api/v1/rgb/alert", func(w http.ResponseWriter, r *http.Request) {
		var a rgb.AlertLight
		if !elevated(gate, w, r) || !decode(w, r, 1<<10, &a) {
			return
		}
		code := lights.SetAlert(r.Context(), a)
		if code == rgb.CodeInvalid {
			reply(w, http.StatusBadRequest, map[string]string{"error": code})
			return
		}
		result := code
		if result == "" {
			result = "ok"
		}
		detail := "off"
		if a.Enabled {
			detail = a.Level + " " + a.Color
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "rgb", Action: "alert", Detail: detail, Result: result})
		if code != "" {
			reply(w, http.StatusInternalServerError, map[string]string{"error": code})
			return
		}
		reply(w, http.StatusOK, lights.Alert())
	})
	mux.HandleFunc("PUT /api/v1/rgb/{id}", func(w http.ResponseWriter, r *http.Request) {
		var setting rgb.Setting
		if !elevated(gate, w, r) || !decode(w, r, 1<<10, &setting) {
			return
		}
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			reply(w, http.StatusNotFound, map[string]string{"error": rgb.CodeNotFound})
			return
		}
		name, code := lights.Apply(r.Context(), id, setting)
		if code == rgb.CodeInvalid || code == rgb.CodeNotFound {
			reply(w, rgbStatus(code), map[string]string{"error": code})
			return
		}
		detail := strings.TrimSpace(setting.Action + " " + setting.Color + setting.Mode)
		result := code
		if result == "" {
			result = "ok"
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "rgb", VM: name, Action: "set", Detail: detail, Result: result})
		if code != "" {
			reply(w, rgbStatus(code), map[string]string{"error": code})
			return
		}
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})
}

func rgbStatus(code string) int {
	switch code {
	case rgb.CodeInvalid:
		return http.StatusBadRequest
	case rgb.CodeNotFound:
		return http.StatusNotFound
	case rgb.CodeUnavailable:
		return http.StatusServiceUnavailable
	case rgb.CodeUnsupported:
		return http.StatusConflict
	}
	return http.StatusBadGateway
}
