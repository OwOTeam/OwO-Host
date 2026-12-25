package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"owohost/internal/auth"
	"owohost/internal/connections"
	"owohost/internal/i18n"
	"owohost/internal/journal"
	"owohost/internal/pty"
	"owohost/internal/shell"
	"owohost/internal/sshconn"
	"owohost/internal/sshkeys"
	"owohost/internal/terminal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"
)

// Terminal is what the terminal, connection and key pages need. main builds it only when a
// password is set and the panel was started with -terminal.
type Terminal struct {
	Gate        *auth.Gate
	Table       *terminal.Table
	Connections *connections.Store
	Keys        *sshkeys.Store
	KnownHosts  string // confirmed SSH host keys
	Authorized  string // this host's authorized_keys
	Record      *journal.Journal
}

// ClosedFunc writes a terminal's end to the journal; main passes it to terminal.NewTable.
func ClosedFunc(record *journal.Journal) func(terminal.Info, string) {
	return func(info terminal.Info, reason string) {
		duration := time.Since(info.Started).Round(time.Second).String()
		record.Add(journal.Entry{Client: info.Client, Kind: "terminal", VM: info.Label, Action: "close", Detail: duration, Result: reason})
	}
}

// TerminalOwner tells terminal.NewTable whether the login that opened a terminal may keep it:
// terminals are for super users only.
func TerminalOwner(gate *auth.Gate) func(token string) bool {
	return func(token string) bool {
		a, ok := gate.Owner(token)
		return ok && a.Super
	}
}

// elevated refuses the request unless the password was entered again recently.
func (t *Terminal) elevated(w http.ResponseWriter, r *http.Request) bool {
	if t.Gate.Elevated(sessionToken(r)) {
		return true
	}
	reply(w, http.StatusForbidden, map[string]string{"error": "elevationRequired"})
	return false
}

func decode(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v)
	if errors.Is(err, errSignedOut) {
		reply(w, http.StatusUnauthorized, map[string]string{"error": "loginRequired"})
		return false
	}
	if err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
		return false
	}
	return true
}

func RegisterTerminal(mux *http.ServeMux, t *Terminal) {
	t.registerSessions(mux)
	t.registerConnections(mux)
	t.registerKeys(mux)
}

// target is what a new terminal connects to.
type target struct {
	label string
	local *shell.Program
	ssh   *connections.Connection
}

func (t *Terminal) resolve(id string) (target, bool) {
	if strings.HasPrefix(id, "local:") {
		i := slices.IndexFunc(shell.Detect(), func(p shell.Program) bool { return p.ID == id })
		if i < 0 {
			return target{}, false
		}
		p := shell.Detect()[i]
		return target{label: i18n.T("This host: %s", p.Name), local: &p}, true
	}
	c, err := t.Connections.Get(id)
	if err != nil {
		return target{}, false
	}
	if c.Kind == "local" {
		return target{label: c.Name, local: &shell.Program{ID: c.ID, Name: c.Name, Path: c.Program, Args: c.Args}}, true
	}
	return target{label: "ssh " + c.User + "@" + c.Host, ssh: &c}, true
}

func (t *Terminal) registerSessions(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/terminal/targets", func(w http.ResponseWriter, r *http.Request) {
		saved, err := t.Connections.List()
		if err != nil {
			slog.Error("read connections", "error", err)
			saved = []connections.Connection{}
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "shells": shell.Detect(), "connections": saved})
	})

	mux.HandleFunc("POST /api/v1/terminal/sessions", func(w http.ResponseWriter, r *http.Request) {
		if !t.elevated(w, r) {
			return
		}
		var body struct {
			Target, Password, Passphrase, Trust string
			Cols, Rows                          int
		}
		if !decode(w, r, 8<<10, &body) {
			return
		}
		to, ok := t.resolve(body.Target)
		if !ok {
			reply(w, http.StatusNotFound, map[string]string{"error": "notFound"})
			return
		}
		session, problem := t.open(r.Context(), to, body.Password, body.Passphrase, body.Trust, body.Cols, body.Rows)
		result := "ok"
		if problem != nil {
			result = problem["error"].(string)
		}
		t.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "terminal", VM: to.label, Action: "open", Result: result})
		if problem != nil {
			status := problem["status"].(int)
			delete(problem, "status")
			reply(w, status, problem)
			return
		}
		id, err := t.Table.Add(sessionToken(r), clientAddress(r), to.label, session)
		if err != nil {
			session.Close()
			reply(w, http.StatusTooManyRequests, map[string]any{"error": "tooMany", "max": terminal.MaxPerOwner})
			return
		}
		reply(w, http.StatusCreated, map[string]string{"id": id, "label": to.label})
	})

	mux.HandleFunc("GET /api/v1/terminal/sessions/{id}/io", func(w http.ResponseWriter, r *http.Request) {
		owner, id := sessionToken(r), r.PathValue("id")
		if !t.Table.Owned(owner, id) {
			reply(w, http.StatusNotFound, map[string]string{"error": "notFound"})
			return
		}
		// Accept refuses an Origin other than this host, which cross-origin protection does not
		// check for GET requests such as this upgrade.
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		session, err := t.Table.Attach(owner, id)
		if err != nil {
			conn.Close(websocket.StatusPolicyViolation, "in use")
			return
		}
		t.relay(r.Context(), conn, id, session)
	})

	mux.HandleFunc("DELETE /api/v1/terminal/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !t.Table.Owned(sessionToken(r), r.PathValue("id")) {
			reply(w, http.StatusNotFound, map[string]string{"error": "notFound"})
			return
		}
		t.Table.Close(r.PathValue("id"), "closed")
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})
}

// open starts the shell. A problem is the JSON error reply with its HTTP status under "status".
func (t *Terminal) open(ctx context.Context, to target, password, passphrase, trust string, cols, rows int) (terminal.Session, map[string]any) {
	fail := func(status int, code string) map[string]any { return map[string]any{"status": status, "error": code} }
	if to.local != nil {
		if !shell.Custom(to.local.Path) {
			return nil, fail(http.StatusBadRequest, "programMissing")
		}
		p, err := pty.Start(pty.Command{Path: to.local.Path, Args: to.local.Args, Dir: shell.Home(), Env: shell.Env()}, cols, rows)
		if errors.Is(err, pty.ErrUnsupported) {
			return nil, fail(http.StatusNotImplemented, "unsupported")
		}
		if err != nil {
			slog.Warn("start terminal", "program", to.local.Path, "error", err)
			return nil, fail(http.StatusBadGateway, "startFailed")
		}
		return p, nil
	}
	c := to.ssh
	dest := sshconn.Target{Host: c.Host, Port: c.Port, User: c.User, Trust: trust}
	if c.Auth == "key" {
		signer, err := t.signer(c.KeyID, passphrase)
		switch {
		case errors.Is(err, sshkeys.ErrNeedsPassphrase):
			return nil, fail(http.StatusBadRequest, "passphraseRequired")
		case errors.Is(err, sshkeys.ErrPassphrase):
			return nil, fail(http.StatusBadRequest, "badPassphrase")
		case err != nil:
			slog.Warn("ssh key", "key", c.KeyID, "error", err)
			return nil, fail(http.StatusConflict, "keyMissing")
		}
		dest.Signer = signer
	} else if password == "" {
		return nil, fail(http.StatusBadRequest, "passwordRequired")
	} else {
		dest.Password = password // only a password connection may send one
	}
	dial, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	s, err := sshconn.Dial(dial, dest, t.KnownHosts, cols, rows)
	var unknown *sshconn.UnknownHost
	var changed *sshconn.ChangedHost
	switch {
	case err == nil:
		return s, nil
	case errors.As(err, &unknown):
		return nil, map[string]any{"status": http.StatusConflict, "error": "unknownHost", "fingerprint": unknown.Fingerprint, "keyType": unknown.KeyType}
	case errors.As(err, &changed):
		return nil, map[string]any{"status": http.StatusConflict, "error": "hostKeyChanged", "fingerprint": changed.Fingerprint, "expected": changed.Expected}
	case errors.Is(err, sshconn.ErrAuth):
		return nil, fail(http.StatusBadRequest, "authFailed")
	default:
		slog.Warn("ssh", "host", c.Host, "error", err)
		return nil, fail(http.StatusBadGateway, "unreachable")
	}
}

// hostKeyDir is the panel user's ~/.ssh, where authorized_keys is too.
func (t *Terminal) hostKeyDir() string { return filepath.Dir(t.Authorized) }

// signer unlocks the key a connection names: one of the panel's pairs, or a file in ~/.ssh.
func (t *Terminal) signer(id, passphrase string) (ssh.Signer, error) {
	if name, ok := strings.CutPrefix(id, sshkeys.HostKeyPrefix); ok {
		return sshkeys.HostSigner(t.hostKeyDir(), name, passphrase)
	}
	return t.Keys.Signer(id)
}

// inputWait is how long a program with a full input queue may take nothing before its terminal ends.
var inputWait = 30 * time.Second

// relay copies output to the browser as binary messages and input back; a text message is a
// control message such as {"type":"resize","cols":120,"rows":40}.
func (t *Terminal) relay(ctx context.Context, conn *websocket.Conn, id string, session terminal.Session) {
	conn.SetReadLimit(64 << 10)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	input := terminal.NewInput(session)
	go func() {
		defer cancel()
		buf := make([]byte, 32<<10)
		for {
			n, err := session.Read(buf)
			if n > 0 {
				write, done := context.WithTimeout(ctx, 30*time.Second)
				werr := conn.Write(write, websocket.MessageBinary, buf[:n])
				done()
				if werr != nil {
					return
				}
			}
			if err != nil {
				// Closed by the table (idle, signed out, closed from the page) or the program exited.
				reason := t.Table.Reason(id)
				if reason == "" {
					reason = "exited"
					t.Table.Close(id, reason)
					t.Table.Reason(id)
				}
				conn.Close(websocket.StatusNormalClosure, reason)
				return
			}
		}
	}()
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			input.End(200 * time.Millisecond)
			t.Table.Close(id, "disconnected")
			conn.CloseNow()
			return
		}
		if kind == websocket.MessageBinary {
			t.Table.Touch(id)
			if !input.Put(data, inputWait) {
				t.Table.Close(id, "inputFull")
			}
			continue
		}
		var control struct {
			Type       string
			Cols, Rows int
		}
		if json.Unmarshal(data, &control) == nil && control.Type == "resize" {
			session.Resize(control.Cols, control.Rows)
		}
	}
}

func (t *Terminal) registerConnections(mux *http.ServeMux) {
	save := func(w http.ResponseWriter, r *http.Request, id string) {
		if !t.elevated(w, r) {
			return
		}
		var c connections.Connection
		if !decode(w, r, 16<<10, &c) {
			return
		}
		c.ID = id
		if c.Kind == "local" && !shell.Custom(c.Program) {
			reply(w, http.StatusBadRequest, map[string]string{"error": "programMissing"})
			return
		}
		if c.Kind == "ssh" && c.Auth == "key" {
			// An encrypted key is there; it only needs its passphrase when connecting.
			if _, err := t.signer(c.KeyID, ""); err != nil && !errors.Is(err, sshkeys.ErrNeedsPassphrase) {
				reply(w, http.StatusBadRequest, map[string]string{"error": "keyMissing"})
				return
			}
		}
		saved, err := t.Connections.Save(c)
		result := "ok"
		switch {
		case errors.Is(err, connections.ErrInvalid):
			result = "invalid"
		case errors.Is(err, connections.ErrNotFound):
			result = "notFound"
		case err != nil:
			slog.Error("save connection", "error", err)
			result = "failed"
		}
		t.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "terminal", VM: c.Name, Action: "saveConnection", Result: result})
		switch result {
		case "ok":
			reply(w, http.StatusOK, saved)
		case "notFound":
			reply(w, http.StatusNotFound, map[string]string{"error": result})
		case "invalid":
			reply(w, http.StatusBadRequest, map[string]string{"error": result})
		default:
			reply(w, http.StatusInternalServerError, map[string]string{"error": result})
		}
	}
	mux.HandleFunc("POST /api/v1/connections", func(w http.ResponseWriter, r *http.Request) { save(w, r, "") })
	mux.HandleFunc("PUT /api/v1/connections/{id}", func(w http.ResponseWriter, r *http.Request) { save(w, r, r.PathValue("id")) })
	mux.HandleFunc("DELETE /api/v1/connections/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !t.elevated(w, r) {
			return
		}
		c, err := t.Connections.Get(r.PathValue("id"))
		if err == nil {
			err = t.Connections.Delete(c.ID)
		}
		if err != nil {
			reply(w, http.StatusNotFound, map[string]string{"error": "notFound"})
			return
		}
		t.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "terminal", VM: c.Name, Action: "deleteConnection", Result: "ok"})
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})
}

func (t *Terminal) registerKeys(mux *http.ServeMux) {
	keyError := func(w http.ResponseWriter, err error) string {
		code, status := "failed", http.StatusInternalServerError
		switch {
		case errors.Is(err, sshkeys.ErrInvalidKey):
			code, status = "invalidKey", http.StatusBadRequest
		case errors.Is(err, sshkeys.ErrInvalidName), errors.Is(err, sshkeys.ErrKind):
			code, status = "invalid", http.StatusBadRequest
		case errors.Is(err, sshkeys.ErrDuplicate):
			code, status = "duplicate", http.StatusConflict
		case errors.Is(err, sshkeys.ErrChanged):
			code, status = "changed", http.StatusConflict
		case errors.Is(err, sshkeys.ErrNoSuchKey):
			code, status = "notFound", http.StatusNotFound
		default:
			slog.Error("ssh keys", "error", err)
		}
		reply(w, status, map[string]string{"error": code})
		return code
	}

	mux.HandleFunc("GET /api/v1/keys", func(w http.ResponseWriter, r *http.Request) {
		pairs, err := t.Keys.List()
		if err != nil {
			keyError(w, err)
			return
		}
		authorized, err := sshkeys.ReadAuthorized(t.Authorized)
		if err != nil {
			keyError(w, err)
			return
		}
		hostKeys, err := sshkeys.ListHost(t.hostKeyDir())
		if err != nil {
			keyError(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "pairs": pairs, "authorized": authorized, "hostKeys": hostKeys, "hostKeyDir": t.hostKeyDir()})
	})

	mux.HandleFunc("POST /api/v1/keys", func(w http.ResponseWriter, r *http.Request) {
		if !t.elevated(w, r) {
			return
		}
		var body struct {
			Name, Type, Passphrase string
			Authorize, Download    bool
		}
		if !decode(w, r, 4<<10, &body) {
			return
		}
		pair, private, err := t.Keys.Generate(body.Name, body.Type, body.Download, body.Passphrase)
		if err != nil {
			keyError(w, err)
			return
		}
		t.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "keys", Action: "generate", Detail: pair.Name + " " + pair.Fingerprint, Result: "ok"})
		authorized := ""
		if body.Authorize {
			authorized = "ok"
			current, err := sshkeys.ReadAuthorized(t.Authorized)
			if err == nil {
				err = sshkeys.Add(t.Authorized, current.Version, pair.PublicKey)
			}
			if err != nil {
				slog.Warn("authorize new key", "error", err)
				authorized = "failed"
			}
			t.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "keys", Action: "authorize", Detail: pair.Fingerprint, Result: authorized})
		}
		if body.Download {
			t.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "keys", Action: "download", Detail: pair.Fingerprint, Result: "ok"})
		}
		reply(w, http.StatusOK, map[string]any{"pair": pair, "privateKey": string(private), "authorized": authorized})
	})

	mux.HandleFunc("DELETE /api/v1/keys/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !t.elevated(w, r) {
			return
		}
		pair, err := t.Keys.Get(r.PathValue("id"))
		if err == nil {
			err = t.Keys.Delete(pair.ID)
		}
		if err != nil {
			keyError(w, err)
			return
		}
		t.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "keys", Action: "delete", Detail: pair.Name + " " + pair.Fingerprint, Result: "ok"})
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})

	mux.HandleFunc("POST /api/v1/keys/authorized", func(w http.ResponseWriter, r *http.Request) {
		if !t.elevated(w, r) {
			return
		}
		var body struct{ Version, Line string }
		if !decode(w, r, 16<<10, &body) {
			return
		}
		result := "ok"
		if err := sshkeys.Add(t.Authorized, body.Version, body.Line); err != nil {
			result = keyError(w, err)
		}
		t.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "keys", Action: "authorize", Result: result})
		if result == "ok" {
			reply(w, http.StatusOK, map[string]string{"result": "ok"})
		}
	})

	mux.HandleFunc("POST /api/v1/keys/authorized/remove", func(w http.ResponseWriter, r *http.Request) {
		if !t.elevated(w, r) {
			return
		}
		var body struct{ Version, Fingerprint string }
		if !decode(w, r, 4<<10, &body) {
			return
		}
		result := "ok"
		if err := sshkeys.Remove(t.Authorized, body.Version, body.Fingerprint); err != nil {
			result = keyError(w, err)
		}
		t.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "keys", Action: "unauthorize", Detail: body.Fingerprint, Result: result})
		if result == "ok" {
			reply(w, http.StatusOK, map[string]string{"result": "ok"})
		}
	})
}
