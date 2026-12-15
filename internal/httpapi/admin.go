package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"owovm/internal/auth"
	"owovm/internal/devices"
	"owovm/internal/journal"
	"runtime"
	"strings"
	"time"
)

// Admin passes the host access pages' requests to the root helper (owovm admin-agent) over its
// Unix socket. The helper checks every request; the panel adds the login, the second password
// prompt for changes and the journal.
type Admin struct {
	Gate   *auth.Gate
	Record *journal.Journal
	client *http.Client
}

func NewAdmin(gate *auth.Gate, record *journal.Journal, socket string) *Admin {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}
	return &Admin{Gate: gate, Record: record, client: &http.Client{Transport: &http.Transport{DialContext: dial}}}
}

// adminRoute is one operation. action names it in the journal; an empty action is a read.
type adminRoute struct {
	method, path, action string
	timeout              time.Duration
}

var adminRoutes = []adminRoute{
	{"GET", "/wireguard", "", 0},
	{"POST", "/wireguard/install", "wgInstall", 11 * time.Minute},
	{"POST", "/wireguard/interfaces", "wgCreate", 0},
	{"DELETE", "/wireguard/interfaces/{name}", "wgDelete", 0},
	{"POST", "/wireguard/interfaces/{name}/service", "wgService", 0},
	{"POST", "/wireguard/interfaces/{name}/peers", "wgPeerAdd", 0},
	{"PUT", "/wireguard/interfaces/{name}/peers/{id}", "wgPeerChange", 0},
	{"DELETE", "/wireguard/interfaces/{name}/peers/{id}", "wgPeerDelete", 0},
	{"POST", "/wireguard/interfaces/{name}/peers/{id}/config", "wgPeerExport", 0},
	{"POST", "/wireguard/interfaces/{name}/peers/{id}/rotate", "wgPeerRotate", 0},
	{"PUT", "/wireguard/interfaces/{name}", "wgSettings", 0},
	{"GET", "/wireguard/interfaces/{name}/adopt", "", 0},
	{"POST", "/wireguard/interfaces/{name}/adopt", "wgAdopt", 0},
	{"GET", "/wireguard/interfaces/{name}/diagnose", "", 0},
	{"POST", "/wireguard/interfaces/{name}/repair", "wgRepair", 0},
	{"GET", "/accounts", "", 0},
	{"POST", "/accounts/users", "userCreate", 0},
	{"DELETE", "/accounts/users/{name}", "userDelete", 0},
	{"PUT", "/accounts/users/{name}/ssh", "userSSH", 0},
	{"PUT", "/accounts/users/{name}/password", "userPassword", 0},
	{"GET", "/accounts/users/{name}/keys", "", 0},
	{"PUT", "/accounts/users/{name}/keys", "userKeys", 0},
	{"POST", "/accounts/groups", "groupCreate", 0},
	{"DELETE", "/accounts/groups/{name}", "groupDelete", 0},
	{"POST", "/accounts/groups/{name}/members", "groupMember", 0},
	{"GET", "/certs", "", 0},
	{"POST", "/certs/ca", "caCreate", 0},
	{"POST", "/certs", "certIssue", 0},
	{"POST", "/certs/{serial}/revoke", "certRevoke", 0},
	{"GET", "/firewall", "", 0},
	{"PUT", "/firewall", "fwChange", 0},
	{"POST", "/firewall/confirm", "fwConfirm", 0},
	{"POST", "/firewall/revert", "fwRevert", 0},
}

func RegisterAdmin(mux *http.ServeMux, a *Admin) {
	// features lists the pages the helper serves; before it answers, what this system would offer.
	mux.HandleFunc("GET /api/v1/admin", func(w http.ResponseWriter, r *http.Request) {
		features := []string{}
		switch runtime.GOOS {
		case "linux":
			features = []string{"wireguard", "accounts", "certs", "firewall"}
		case "windows":
			features = []string{"firewall"}
		}
		running := false
		if len(features) > 0 {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			status, body, err := a.call(ctx, "GET", "/status", nil)
			var answer struct{ Features []string }
			if running = err == nil && status == http.StatusOK; running && json.Unmarshal(body, &answer) == nil && answer.Features != nil {
				features = answer.Features
			}
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "supported": len(features) > 0, "running": running, "features": features})
	})
	for _, route := range adminRoutes {
		mux.HandleFunc(route.method+" /api/v1/admin"+route.path, a.forward(route))
	}
}

// Firmware asks the helper for the firmware table it reads as root, for the device page.
func (a *Admin) Firmware(ctx context.Context) (devices.Firmware, error) {
	var f devices.Firmware
	status, body, err := a.call(ctx, "GET", "/smbios", nil)
	if err != nil {
		return f, err
	}
	if status != http.StatusOK {
		return f, fmt.Errorf("admin helper answered %d", status)
	}
	return f, json.Unmarshal(body, &f)
}

func (a *Admin) call(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://owovm-admin/v1"+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	res, err := a.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return res.StatusCode, data, err
}

func (a *Admin) forward(route adminRoute) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		change := route.action != ""
		if change && !a.Gate.Elevated(sessionToken(r)) {
			reply(w, http.StatusForbidden, map[string]string{"error": "elevationRequired"})
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		timeout := route.timeout
		if timeout == 0 {
			timeout = 2 * time.Minute
		}
		// A change runs to the end even if the browser goes away, so the journal says what happened.
		ctx := r.Context()
		if change {
			ctx = context.WithoutCancel(ctx)
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		path := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v1/admin")
		status, answer, err := a.call(ctx, r.Method, path, body)
		if err != nil {
			slog.Warn("admin helper unreachable", "error", err)
			status, answer = http.StatusServiceUnavailable, []byte(`{"error":"agentOff"}`)
		}
		if change {
			a.Record.Add(journal.Entry{Client: clientAddress(r), Kind: "admin", Action: route.action, Detail: subject(r, body), Result: outcome(status, answer)})
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		w.Write(answer)
	}
}

// subject is what a change touched, for the journal: the names in the path, else the name or user
// in the body. Passwords and keys in the body are never read here.
func subject(r *http.Request, body []byte) string {
	var parts []string
	for _, key := range []string{"name", "id", "serial"} {
		if v := r.PathValue(key); v != "" {
			parts = append(parts, v)
		}
	}
	var fields struct{ Name, User, Action string }
	if json.Unmarshal(body, &fields) == nil {
		for _, v := range []string{fields.Name, fields.User, fields.Action} {
			if v != "" {
				parts = append(parts, v)
			}
		}
	}
	detail := strings.Join(parts, " ")
	if runes := []rune(detail); len(runes) > 120 { // a refused request may carry anything
		detail = string(runes[:120])
	}
	return detail
}

func outcome(status int, answer []byte) string {
	if status >= 200 && status < 300 {
		return "ok"
	}
	var e struct{ Error string }
	if json.Unmarshal(answer, &e) != nil || e.Error == "" {
		return "failed"
	}
	return e.Error
}
