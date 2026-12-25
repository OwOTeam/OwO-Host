package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"owohost/internal/access"
	"owohost/internal/auth"
	"owohost/internal/connlimit"
	"owohost/internal/entry"
	"owohost/internal/journal"
	"owohost/internal/peer"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookie = "owohost_session"
	entryCookie   = "owohost_entry"
)

func cookieValue(c *http.Cookie) string {
	if c == nil {
		return ""
	}
	return c.Value
}

// contentPolicy lets the page load only what the panel serves. The terminal and the console write
// their own style elements, and QR codes and console cursors are data: images. No page may frame it.
const contentPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; " +
	"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// bodyWait is how long a browser that is not signed in, or another panel, may take to send a
// request's body. Signed-in uploads may take as long as they need.
var bodyWait = 30 * time.Second

// recheck is how often a console or event stream makes sure it may stay open.
var recheck = 5 * time.Second

// Secure is SecureHosts for a fixed list of host names.
func Secure(mux *http.ServeMux, gate *auth.Gate, policy *access.Store, door *entry.Gate, hosts []string, record *journal.Journal) http.Handler {
	return SecureHosts(mux, gate, policy, door, func(name string) bool { return slices.Contains(hosts, name) }, record)
}

// SecureHosts wraps every request: it checks the Host header, refuses cross-origin writes and
// requires a session for the API. The signed-in account travels in the request's context.
func SecureHosts(mux *http.ServeMux, gate *auth.Gate, policy *access.Store, door *entry.Gate, known func(host string) bool, record *journal.Journal) http.Handler {
	registerSession(mux, gate, policy, record)
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentPolicy)
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		token, client := sessionToken(r), clientAddress(r)
		account, authenticated := gate.Session(token, client)
		connlimit.Keep(r.Context(), authenticated)
		if !authenticated && r.ContentLength != 0 {
			http.NewResponseController(w).SetReadDeadline(time.Now().Add(bodyWait))
		}
		name, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			name = strings.Trim(r.Host, "[]")
		}
		if !known(strings.ToLower(name)) {
			// With an entry only someone who knows it learns why; to a scan nothing is here.
			if door.Path() == "" || door.IsEntry(r.URL.Path) {
				http.Error(w, "unknown host: add it with owohostctl config host add "+name, http.StatusMisdirectedRequest)
			} else {
				http.NotFound(w, r)
			}
			return
		}
		// Other panels prove themselves per request (a token, or a one-time pairing code), never
		// with a browser's cookies, so they skip the entry and the session.
		if strings.HasPrefix(r.URL.Path, peerPrefix) {
			// Only the peer routes themselves: anything else under the prefix, even the page's
			// catch-all or a path the mux would redirect, answers like an empty server.
			if h, pattern := mux.Handler(r); strings.Contains(pattern, " "+peerPrefix) && path.Clean(r.URL.Path) == r.URL.Path {
				h.ServeHTTP(w, r)
			} else {
				http.NotFound(w, r)
			}
			return
		}
		// Until a browser has opened the entry, the panel looks like nothing is there. The entry
		// always leads home, also for a browser that came through it before.
		if r.Method == http.MethodGet && door.IsEntry(r.URL.Path) {
			http.SetCookie(w, &http.Cookie{Name: entryCookie, Value: door.Token(), Path: "/", MaxAge: 30 * 24 * 3600, HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode})
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		if cookie, _ := r.Cookie(entryCookie); !door.Passed(cookieValue(cookie)) {
			http.NotFound(w, r)
			return
		}
		if authenticated {
			p := policy.Get()
			if strings.HasPrefix(r.URL.Path, "/api/") && !allowed(account, p, r) {
				reply(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
				return
			}
			request := r
			now := func() (auth.Account, bool) {
				a, ok := gate.Session(token, client)
				return a, ok && allowed(a, policy.Get(), request)
			}
			still := func() bool { _, ok := now(); return ok }
			r = r.WithContext(context.WithValue(r.Context(), accountKey{}, signedIn{account, p.Levels(account), now}))
			if r.ContentLength != 0 {
				r.Body = &watchedBody{r.Body, still}
			}
		} else if strings.HasPrefix(r.URL.Path, "/api/") && !open(r) {
			reply(w, http.StatusUnauthorized, map[string]string{"error": "loginRequired"})
			return
		}
		protected.ServeHTTP(w, r)
	})
}

var errSignedOut = errors.New("the account may not make this request any more")

// watchedBody ends once the account may no longer make the request. The sender decides how long a
// body takes, so rights that were there when it began may be gone when the last byte arrives.
type watchedBody struct {
	io.ReadCloser
	still func() bool
}

func (b *watchedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if !b.still() {
		return 0, errSignedOut
	}
	return n, err
}

// open are the API routes the login page needs before anyone is signed in.
func open(r *http.Request) bool {
	return r.URL.Path == "/api/v1/session" || r.URL.Path == "/api/v1/login" || (r.URL.Path == titlePath && r.Method == http.MethodGet)
}

type accountKey struct{}

// signedIn is who made a request and what they may do, as Secure found it.
type signedIn struct {
	account auth.Account
	levels  map[access.Section]access.Level
	now     func() (auth.Account, bool) // the account as it is now, and whether it could make the same request
}

// accountOf is the signed-in account of a request that passed Secure.
func accountOf(r *http.Request) (auth.Account, bool) {
	s, ok := r.Context().Value(accountKey{}).(signedIn)
	return s.account, ok
}

// accountNow is the account of a request as it is now, for a decision after the body was read: someone
// who was a super user when the request began may have less by then, and still be signed in.
func accountNow(r *http.Request) (auth.Account, bool) {
	s, ok := r.Context().Value(accountKey{}).(signedIn)
	if !ok {
		return auth.Account{}, false
	}
	return s.now()
}

// may says whether the request's account has at least level in section.
func may(r *http.Request, section access.Section, level access.Level) bool {
	s, _ := r.Context().Value(accountKey{}).(signedIn)
	return s.levels[section] >= level
}

// stillAllowed says whether the session that made the request goes on and may still make it. What
// stays open for long asks again every recheck.
func stillAllowed(r *http.Request) bool {
	s, ok := r.Context().Value(accountKey{}).(signedIn)
	if !ok {
		return true // without an account the route is open to everyone
	}
	_, ok = s.now()
	return ok
}

// userName is who made the request, for the operations journal.
func userName(r *http.Request) string {
	a, _ := accountOf(r)
	return a.Name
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

// loginFailure is the status and code for a refused login or elevation.
func loginFailure(err error) (int, string) {
	switch {
	case errors.Is(err, auth.ErrWrongPassword):
		return http.StatusUnauthorized, "wrongPassword"
	case errors.Is(err, auth.ErrLocked):
		return http.StatusTooManyRequests, "locked"
	case errors.Is(err, auth.ErrNotAllowed):
		return http.StatusForbidden, "notAllowed"
	case errors.Is(err, auth.ErrNoSession):
		return http.StatusUnauthorized, "loginRequired"
	case errors.Is(err, auth.ErrUnavailable):
		return http.StatusServiceUnavailable, "authUnavailable"
	}
	return http.StatusInternalServerError, "invalid"
}

// passwordRefused answers a wrong password given again by someone signed in, and records it like a
// failed login: it guesses the same password.
func passwordRefused(w http.ResponseWriter, r *http.Request, record *journal.Journal, action string, err error) {
	status, code := loginFailure(err)
	if code == "wrongPassword" {
		status = http.StatusForbidden // the session itself is fine
	}
	if !errors.Is(err, auth.ErrStillLocked) {
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "login", Action: action, Result: code})
	}
	reply(w, status, map[string]string{"error": code})
}

// failedLogins bounds what people who are not signed in write into the operation history. Each
// address is locked out after a few, but there may be many addresses.
type failedLogins struct {
	limit *peer.Limit
	mu    sync.Mutex
	quiet bool // that there are too many was noted
}

func newFailedLogins() *failedLogins {
	return &failedLogins{limit: peer.NewLimit(20, time.Minute)}
}

// result is what to note for a failure: its own code, once "flood" when there are too many, or "".
func (f *failedLogins) result(code string, now time.Time) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.limit.Take("", now) {
		f.quiet = false
		return code
	}
	if f.quiet {
		return ""
	}
	f.quiet = true
	return "flood"
}

func registerSession(mux *http.ServeMux, gate *auth.Gate, policy *access.Store, record *journal.Journal) {
	failed := newFailedLogins()
	mux.HandleFunc("GET /api/v1/session", func(w http.ResponseWriter, r *http.Request) {
		account, ok := gate.Session(sessionToken(r), clientAddress(r))
		answer := map[string]any{"schemaVersion": 1, "authenticated": ok}
		if ok {
			answer["user"] = account
			answer["permissions"] = policy.Get().Levels(account)
		}
		reply(w, http.StatusOK, answer)
	})
	mux.HandleFunc("POST /api/v1/login", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ User, Password string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		token, account, err := gate.Login(r.Context(), clientAddress(r), body.User, body.Password)
		if err == nil {
			record.Add(journal.Entry{Client: clientAddress(r), User: account.Name, Kind: "login", Result: "ok"})
			slog.Info("login", "client", clientAddress(r), "user", account.Name)
			setSession(w, r, token, int(auth.SessionTTL.Seconds()))
			reply(w, http.StatusOK, map[string]any{"authenticated": true, "user": account})
			return
		}
		status, code := loginFailure(err)
		// One entry per lockout: a flood of refused logins must not push the others out.
		if errors.Is(err, auth.ErrStillLocked) {
			reply(w, status, map[string]string{"error": code})
			return
		}
		// The name someone tried is kept, like sshd does, so a guessing run is visible.
		if note := failed.result(code, time.Now()); note != "" {
			record.Add(journal.Entry{Client: clientAddress(r), User: shorten(body.User, 32), Kind: "login", Result: note})
		}
		if status >= 500 {
			slog.Error("login", "client", clientAddress(r), "error", err)
		} else {
			slog.Warn("login refused", "client", clientAddress(r), "reason", code)
		}
		reply(w, status, map[string]string{"error": code})
	})
	mux.HandleFunc("POST /api/v1/logout", func(w http.ResponseWriter, r *http.Request) {
		gate.Logout(sessionToken(r))
		setSession(w, r, "", -1)
		reply(w, http.StatusOK, map[string]bool{"authenticated": false})
	})
	// Entering one's own password again unlocks changes to the host for a few minutes.
	mux.HandleFunc("POST /api/v1/elevate", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Password string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		err := gate.Elevate(r.Context(), sessionToken(r), clientAddress(r), body.Password)
		if err == nil {
			reply(w, http.StatusOK, map[string]any{"result": "ok", "seconds": int(auth.ElevatedTTL.Seconds())})
			return
		}
		passwordRefused(w, r, record, "elevate", err)
	})
}

// shorten keeps the first n characters of a string someone typed.
func shorten(s string, n int) string {
	if runes := []rune(s); len(runes) > n {
		return string(runes[:n])
	}
	return s
}
