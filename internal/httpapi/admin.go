package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"owohost/internal/access"
	"owohost/internal/auth"
	"owohost/internal/devices"
	"owohost/internal/hostadmin"
	"owohost/internal/journal"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Admin passes the host access pages' requests to the root helper (owohost admin-agent) over its
// Unix socket. The helper checks every request; the panel adds the login, the second password
// prompt for changes and the journal.
type Admin struct {
	Gate   *auth.Gate
	Record *journal.Journal
	policy *access.Store
	client *hostadmin.Client
}

func NewAdmin(gate *auth.Gate, policy *access.Store, record *journal.Journal, client *hostadmin.Client) *Admin {
	return &Admin{Gate: gate, Record: record, policy: policy, client: client}
}

// adminRoute is one operation. action names it in the journal; an empty action is a read.
type adminRoute struct {
	method, path, action string
	timeout              time.Duration
}

var adminRoutes = []adminRoute{
	{"POST", "/components/{id}/install", "componentInstall", 16 * time.Minute},
	{"GET", "/wireguard", "", 0},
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
	{"POST", "/wireguard/clients", "wgClientCreate", 0},
	{"POST", "/wireguard/clients/import", "wgClientImport", 0},
	{"PUT", "/wireguard/clients/{name}", "wgClientChange", 0},
	{"DELETE", "/wireguard/clients/{name}", "wgClientDelete", 0},
	{"POST", "/wireguard/clients/{name}/service", "wgClientService", 0},
	{"POST", "/wireguard/clients/{name}/adopt", "wgClientAdopt", 0},
	{"GET", "/wireguard/clients/{name}/diagnose", "", 0},
	{"GET", "/dns", "", 0},
	{"PUT", "/dns", "dnsSettings", 0},
	{"POST", "/dns/records", "dnsRecordAdd", 0},
	{"PUT", "/dns/records/{name}", "dnsRecordChange", 0},
	{"DELETE", "/dns/records/{name}", "dnsRecordDelete", 0},
	{"POST", "/dns/groups", "dnsGroupAdd", 0},
	{"PUT", "/dns/groups/{name}", "dnsGroupChange", 0},
	{"DELETE", "/dns/groups/{name}", "dnsGroupDelete", 0},
	{"GET", "/dns/diagnose", "", 0},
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
	{"GET", "/events", "", 0},
	{"GET", "/services", "", 0},
	{"GET", "/services/{name}/logs", "", 0},
	{"POST", "/services/{name}", "service", 0},
	{"GET", "/usb", "", 0},
	{"POST", "/usb/mount", "usbMount", 2 * time.Minute},
	{"POST", "/usb/unmount", "usbUnmount", 2 * time.Minute},
	{"POST", "/usb/eject", "usbEject", 3 * time.Minute},
	{"GET", "/cleanup", "", 0},
	{"GET", "/logs/{kind}", "", 0},
	{"GET", "/cockpit", "", 0},
	{"POST", "/cockpit/install", "cockpitInstall", 17 * time.Minute},
	{"GET", "/backups", "", 0}, // deleting has its own route: it asks for the password every time
	{"POST", "/cleanup/{id}", "cleanup", 16 * time.Minute},
}

func RegisterAdmin(mux *http.ServeMux, a *Admin) {
	// features lists the pages the helper serves; before it answers, what this system would offer.
	mux.HandleFunc("GET /api/v1/admin", func(w http.ResponseWriter, r *http.Request) {
		features := []string{}
		switch runtime.GOOS {
		case "linux":
			features = []string{"wireguard", "dns", "accounts", "certs", "firewall", "disks", "events", "services", "usb", "cleanup", "logs", "cockpit", "backups"}
		case "windows":
			features = []string{"firewall", "disks", "events", "services"}
		}
		running := false
		if len(features) > 0 {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			status, body, err := a.client.Do(ctx, "GET", "/status", nil)
			var answer struct{ Features []string }
			if running = err == nil && status == http.StatusOK; running && json.Unmarshal(body, &answer) == nil && answer.Features != nil {
				features = answer.Features
			}
		}
		// Each account sees only the pages its permissions open.
		features = slices.DeleteFunc(features, func(f string) bool { return f == "auth" || !may(r, adminFeatureSection(f), access.View) })
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "supported": len(features) > 0, "running": running, "features": features})
	})
	for _, route := range adminRoutes {
		mux.HandleFunc(route.method+" /api/v1/admin"+route.path, a.forward(route))
	}
}

// Firmware asks the helper for the firmware table it reads as root, for the device page.
func (a *Admin) Firmware(ctx context.Context) (devices.Firmware, error) {
	var f devices.Firmware
	return f, a.client.Get(ctx, "/smbios", &f)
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
		account, ok := accountNow(r)
		if !ok {
			reply(w, http.StatusUnauthorized, map[string]string{"error": "loginRequired"})
			return
		}
		if !account.Super {
			grants, ok := givesRights(route.action, r.PathValue("name"), body, a.policy.Get())
			if !ok {
				reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
				return
			}
			name, ok := opensAccount(route.action, r.PathValue("name"), body)
			if !ok {
				reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
				return
			}
			if name != "" && name != account.Name {
				if grants, err = a.superOnly(r.Context(), name); err != nil {
					reply(w, http.StatusServiceUnavailable, map[string]string{"error": "agentOff"})
					return
				}
			}
			if grants {
				a.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "admin", Action: route.action, Detail: subject(r, body), Result: "superOnly"})
				reply(w, http.StatusForbidden, map[string]string{"error": "superOnly"})
				return
			}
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
		if r.URL.RawQuery != "" { // filters, such as the logs page's
			path += "?" + r.URL.RawQuery
		}
		status, answer, err := a.client.Do(ctx, r.Method, path, body)
		if err != nil {
			slog.Warn("admin helper unreachable", "error", err)
			status, answer = http.StatusServiceUnavailable, []byte(`{"error":"`+hostadmin.CodeOff+`"}`)
		}
		if change {
			a.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "admin", Action: route.action, Detail: subject(r, body), Result: outcome(status, answer)})
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		w.Write(answer)
	}
}

// givesRights says whether an account change would put someone into a permission group: by joining a
// system group it lists, or by a new account whose name, or whose group of the same name, it lists.
// Only super users decide that. ok is false for a body that cannot be read.
func givesRights(action, group string, body []byte, p access.Policy) (grants, ok bool) {
	listed := auth.Account{}
	switch action {
	case "groupMember":
		var change struct{ Member bool }
		if json.Unmarshal(body, &change) != nil {
			return false, false
		}
		if change.Member {
			listed.Groups = []string{group}
		}
	case "userCreate":
		var user struct {
			Name   string
			Groups []string
		}
		if json.Unmarshal(body, &user) != nil {
			return false, false
		}
		listed.Name, listed.Groups = user.Name, append(user.Groups, user.Name)
	}
	return p.MaySignIn(listed), true
}

// opensAccount names the account a change lets one sign in as: by its password, its public keys or a
// certificate. "" is a change that opens none; ok is false for a body that cannot be read.
func opensAccount(action, name string, body []byte) (account string, ok bool) {
	switch action {
	case "userPassword", "userKeys":
		return name, true
	case "certIssue":
		var cert struct{ User string }
		err := json.Unmarshal(body, &cert)
		return cert.User, err == nil
	}
	return "", true
}

// superOnly says whether only a super user may open the account for someone else: the panel's own
// user, who owns the panel's files, and accounts in a permission group.
func (a *Admin) superOnly(ctx context.Context, name string) (bool, error) {
	var view struct {
		Users []struct {
			Name   string
			Groups []string
			Self   bool
		}
	}
	if err := a.client.Get(ctx, "/accounts", &view); err != nil {
		return false, err
	}
	for _, u := range view.Users {
		if u.Name == name {
			return u.Self || a.policy.Get().MaySignIn(auth.Account{Name: u.Name, Groups: u.Groups}), nil
		}
	}
	return false, nil // the helper answers for a name it does not know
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
	var fields struct {
		Name, User, Action, Partition, Disk string
		Records                             []struct{ Name string }
	}
	if json.Unmarshal(body, &fields) == nil {
		for _, v := range []string{fields.Name, fields.User, fields.Action, fields.Partition, fields.Disk} {
			if v != "" && !slices.Contains(parts, v) {
				parts = append(parts, v)
			}
		}
		for _, r := range fields.Records {
			parts = append(parts, r.Name)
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
