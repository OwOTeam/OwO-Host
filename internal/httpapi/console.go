package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/vnc"

	"github.com/coder/websocket"
)

// Consoles says where a machine's VNC console listens. Codes: notFound, consoleOff, unavailable.
type Consoles interface {
	Console(id string) (port int, password, code string)
	// ConsolePointer reports whether the machine has the mouse the console needs.
	ConsolePointer(id string) bool
}

// Console relays VMware's VNC console of a machine to the browser. The panel signs in to VNC
// itself, so the password never leaves the host.
type Console struct {
	Machines *inventory.Monitor
	Consoles Consoles
	// Resize asks the guest for a resolution. Codes: noTools, unsupported, screenFailed.
	Resize func(ctx context.Context, vmxPath string, width, height int) (code string)
	Record *journal.Journal
	// Check is how often a relay makes sure its user may still use it.
	Check time.Duration
}

// The sizes a guest may be asked for.
const (
	minScreenWidth, maxScreenWidth   = 320, 7680
	minScreenHeight, maxScreenHeight = 200, 4320
)

var consoleStatus = map[string]int{
	"notFound":     http.StatusNotFound,
	"consoleOff":   http.StatusConflict,
	"notRunning":   http.StatusConflict,
	"unavailable":  http.StatusBadGateway,
	"unreachable":  http.StatusBadGateway,
	"authFailed":   http.StatusBadGateway,
	"invalidSize":  http.StatusBadRequest,
	"noTools":      http.StatusConflict,
	"unsupported":  http.StatusNotImplemented,
	"screenFailed": http.StatusBadGateway,
}

func RegisterConsole(mux *http.ServeMux, c *Console) {
	if c.Check == 0 {
		c.Check = recheck
	}
	mux.HandleFunc("GET /api/v1/vms/{id}/console", func(w http.ResponseWriter, r *http.Request) {
		m, ok := c.machine(r.PathValue("id"))
		if !ok {
			c.fail(w, "notFound")
			return
		}
		_, _, code := c.Consoles.Console(m.ID)
		if code == "notFound" || code == "unavailable" {
			c.fail(w, code)
			return
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "enabled": code == "", "running": m.Power == "poweredOn",
			"pointer": code == "" && c.Consoles.ConsolePointer(m.ID)})
	})

	// Following a window asks often and changes nothing that lasts, so the journal leaves it out.
	mux.HandleFunc("PUT /api/v1/vms/{id}/console/size", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Width, Height int }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body) != nil ||
			body.Width < minScreenWidth || body.Width > maxScreenWidth || body.Height < minScreenHeight || body.Height > maxScreenHeight {
			c.fail(w, "invalidSize")
			return
		}
		m, ok := c.machine(r.PathValue("id"))
		if !ok {
			c.fail(w, "notFound")
			return
		}
		if m.Power != "poweredOn" {
			c.fail(w, "notRunning")
			return
		}
		if code := c.Resize(r.Context(), m.Path, body.Width, body.Height); code != "" {
			c.fail(w, code)
			return
		}
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	})

	mux.HandleFunc("GET /api/v1/vms/{id}/console/ws", func(w http.ResponseWriter, r *http.Request) {
		m, ok := c.machine(r.PathValue("id"))
		if !ok {
			c.fail(w, "notFound")
			return
		}
		note := func(action, detail, result string) {
			c.Record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "vm", VMID: m.ID, VM: m.Name, Action: action, Detail: detail, Result: result})
		}
		upstream, code := c.open(r.Context(), m)
		if code != "" {
			note("console", "", code)
			c.fail(w, code)
			return
		}
		// Accept refuses an Origin other than this host, which cross-origin protection does not
		// check for GET requests such as this upgrade.
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"binary"}})
		if err != nil {
			upstream.Close()
			return
		}
		note("console", "", "ok")
		started := time.Now()
		reason := c.relay(r.Context(), conn, upstream, func() bool { return stillAllowed(r) })
		note("consoleClose", time.Since(started).Round(time.Second).String(), reason)
	})
}

func (c *Console) machine(id string) (inventory.Machine, bool) {
	list := c.Machines.Snapshot().Machines
	i := slices.IndexFunc(list, func(m inventory.Machine) bool { return m.ID == id })
	if i < 0 {
		return inventory.Machine{}, false
	}
	return list[i], true
}

func (c *Console) fail(w http.ResponseWriter, code string) {
	reply(w, consoleStatus[code], map[string]string{"error": code})
}

// open connects to the machine's VNC server and signs in.
func (c *Console) open(ctx context.Context, m inventory.Machine) (net.Conn, string) {
	port, password, code := c.Consoles.Console(m.ID)
	if code != "" {
		return nil, code
	}
	if m.Power != "poweredOn" {
		return nil, "notRunning"
	}
	dial, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(dial, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		slog.Warn("console", "vm", m.Name, "error", err)
		return nil, "unreachable"
	}
	deadline, _ := dial.Deadline()
	conn.SetDeadline(deadline)
	if err := vnc.Login(conn, password); err != nil {
		conn.Close()
		slog.Warn("console", "vm", m.Name, "error", err)
		if errors.Is(err, vnc.ErrAuth) {
			return nil, "authFailed"
		}
		return nil, "unreachable"
	}
	conn.SetDeadline(time.Time{})
	return conn, ""
}

// relay greets the browser and copies both ways until one side ends or the user may no longer use
// it. It says why it ended: closed (the browser), consoleEnded (VMware), signedOut.
func (c *Console) relay(ctx context.Context, conn *websocket.Conn, upstream net.Conn, may func() bool) string {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	conn.SetReadLimit(1 << 20) // pasted text goes in one message
	browser := websocket.NetConn(ctx, conn, websocket.MessageBinary)
	defer browser.Close()
	defer upstream.Close()
	browser.SetDeadline(time.Now().Add(10 * time.Second))
	if err := vnc.Greet(browser); err != nil {
		return "closed"
	}
	browser.SetDeadline(time.Time{})

	var once sync.Once
	reason := ""
	end := func(why string) {
		once.Do(func() {
			reason = why
			browser.Close()
			upstream.Close()
		})
	}
	var copies sync.WaitGroup
	copies.Go(func() {
		io.Copy(browser, upstream)
		end("consoleEnded")
	})
	copies.Go(func() {
		io.Copy(upstream, browser)
		end("closed")
	})
	tick := time.NewTicker(c.Check)
	defer tick.Stop()
	done := make(chan struct{})
	go func() {
		copies.Wait()
		close(done)
	}()
	for {
		select {
		case <-done:
			return reason
		case <-tick.C:
			if !may() {
				end("signedOut")
			}
		}
	}
}
