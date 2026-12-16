package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"owohost/internal/auth"
	"owohost/internal/journal"
	"slices"
	"strings"
)

const sessionCookie = "owohost_session"

// Secure wraps every request: it checks the Host header, refuses cross-origin writes
// and, once a password is set, requires a session for the API. A nil gate means no password.
func Secure(mux *http.ServeMux, gate *auth.Gate, hosts []string, record *journal.Journal) http.Handler {
	registerSession(mux, gate, record)
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			name = strings.Trim(r.Host, "[]")
		}
		if !slices.Contains(hosts, strings.ToLower(name)) {
			http.Error(w, "unknown host", http.StatusMisdirectedRequest)
			return
		}
		open := r.URL.Path == "/api/v1/session" || r.URL.Path == "/api/v1/login" || (r.URL.Path == titlePath && r.Method == http.MethodGet)
		if gate != nil && !open && strings.HasPrefix(r.URL.Path, "/api/") && !signedIn(r, gate) {
			reply(w, http.StatusUnauthorized, map[string]string{"error": "loginRequired"})
			return
		}
		protected.ServeHTTP(w, r)
	})
}

func signedIn(r *http.Request, gate *auth.Gate) bool {
	return gate.Valid(sessionToken(r))
}

// sessionToken is the browser's session cookie, or "" without one.
func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// elevated reports whether the password was entered again lately; if not, it replies so the page asks.
func elevated(gate *auth.Gate, w http.ResponseWriter, r *http.Request) bool {
	if gate.Elevated(sessionToken(r)) {
		return true
	}
	reply(w, http.StatusForbidden, map[string]string{"error": "elevationRequired"})
	return false
}

func clientAddress(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func setSession(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode,
	})
}

func registerSession(mux *http.ServeMux, gate *auth.Gate, record *journal.Journal) {
	mux.HandleFunc("GET /api/v1/session", func(w http.ResponseWriter, r *http.Request) {
		authenticated := gate != nil && signedIn(r, gate)
		reply(w, http.StatusOK, map[string]bool{"authRequired": gate != nil, "authenticated": authenticated})
	})
	if gate == nil {
		return
	}
	mux.HandleFunc("POST /api/v1/login", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Password string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		token, err := gate.Login(clientAddress(r), body.Password)
		outcome := "ok"
		switch {
		case errors.Is(err, auth.ErrLocked):
			outcome = "locked"
		case errors.Is(err, auth.ErrWrongPassword):
			outcome = "wrongPassword"
		}
		if err == nil || outcome != "ok" {
			record.Add(journal.Entry{Client: clientAddress(r), Kind: "login", Result: outcome})
		}
		switch {
		case err == nil:
			setSession(w, r, token, int(auth.SessionTTL.Seconds()))
			reply(w, http.StatusOK, map[string]bool{"authenticated": true})
		case errors.Is(err, auth.ErrLocked):
			reply(w, http.StatusTooManyRequests, map[string]string{"error": "locked"})
		case errors.Is(err, auth.ErrWrongPassword):
			slog.Warn("login failed", "client", clientAddress(r))
			reply(w, http.StatusUnauthorized, map[string]string{"error": "wrongPassword"})
		default:
			slog.Error("login", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "invalid"})
		}
	})
	mux.HandleFunc("POST /api/v1/logout", func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(sessionCookie); err == nil {
			gate.Logout(cookie.Value)
		}
		setSession(w, r, "", -1)
		reply(w, http.StatusOK, map[string]bool{"authenticated": false})
	})
}
