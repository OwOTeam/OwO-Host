package vmware

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"owohost/internal/vmx"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"owohost/internal/inventory"
	"owohost/internal/peercred"
)

const Media = "application/vnd.vmware.vmw.rest-v1+json"

// vmrest answers HTTP 500 with this code while the guest reports no IP, for example without VMware Tools.
const codeNoGuestIP = 118

type Client struct {
	base           string
	account        sync.RWMutex // user and password can change from the settings page
	user, password string
	http, writer   *http.Client // writer waits longer for power changes
	failures       sync.Map     // route -> last logged cause
	pauses         pauseLogs    // what running machines' logs say about pausing
	VMRun          string       // vmrun executable: restarts and snapshots
	Inventory      string       // Workstation's list of machines, made when missing; "" leaves it alone
	VDiskManager   string       // vmware-vdiskmanager executable: creates and grows disks
	Owner          int          // who may run vmrest on a Unix socket, besides root: this program's user unless set
}

func New(base, user, password string) (*Client, error) {
	u, e := url.Parse(base)
	if e != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid vmrest endpoint")
	}
	refuseRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client := &Client{user: user, password: password, Owner: os.Getuid()}
	var transport http.RoundTripper
	if u.Scheme == "unix" {
		if runtime.GOOS != "linux" || u.Host != "" || !filepath.IsAbs(u.Path) {
			return nil, errors.New("unix vmrest endpoint requires an absolute Linux socket path")
		}
		var dialer net.Dialer
		transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			c, err := dialer.DialContext(ctx, "unix", u.Path)
			if err != nil {
				return nil, err
			}
			if err := client.ownVMRest(peerUID(c)); err != nil {
				c.Close()
				return nil, err
			}
			return c, nil
		}}
		base = "http://localhost"
	} else {
		if u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, errors.New("invalid vmrest endpoint")
		}
		if u.Scheme == "http" && (user != "" || password != "") && u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1" {
			return nil, errors.New("remote credentials require HTTPS")
		}
	}
	client.base = strings.TrimRight(base, "/")
	client.http = &http.Client{Timeout: 3 * time.Second, Transport: transport, CheckRedirect: refuseRedirect}
	client.writer = &http.Client{Timeout: powerTimeout, Transport: transport, CheckRedirect: refuseRedirect}
	return client, nil
}

var peerUID = peercred.UID // tests put another user there

// ownVMRest accepts a vmrest that Owner or root started: its socket lies in /tmp,
// and every request carries the account's password. The refusal is logged like any other failure.
func (c *Client) ownVMRest(uid int, err error) error {
	switch {
	case err != nil:
		return fmt.Errorf("cannot tell who runs vmrest: %w", err)
	case uid != 0 && uid != c.Owner:
		return fmt.Errorf("vmrest's socket belongs to user %d, neither the panel's user (%d) nor root; not used", uid, c.Owner)
	}
	return nil
}

// get logs a route's failure cause when it changes, so polling does not repeat it.
func (c *Client) get(ctx context.Context, route string, out any) string {
	status, cause := c.fetch(ctx, c.http, "GET", route, nil, out)
	if status == "" {
		c.failures.Delete(route)
	} else if last, _ := c.failures.Swap(route, cause); last != cause {
		slog.Warn("vmrest request failed", "route", route, "cause", cause)
	}
	return status
}
func (c *Client) fetch(ctx context.Context, client *http.Client, method, route string, body io.Reader, out any) (status, cause string) {
	req, e := http.NewRequestWithContext(ctx, method, c.base+route, body)
	if e != nil {
		return "invalid", e.Error()
	}
	req.Header.Set("Accept", Media)
	if body != nil {
		req.Header.Set("Content-Type", Media)
	}
	c.account.RLock()
	user, password := c.user, c.password
	c.account.RUnlock()
	if user != "" {
		req.SetBasicAuth(user, password)
	}
	res, e := client.Do(req)
	if e != nil {
		var certificate *tls.CertificateVerificationError
		if errors.As(e, &certificate) {
			return "certificate", e.Error()
		}
		return "offline", e.Error()
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		detail, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		cause = fmt.Sprintf("HTTP %d %s", res.StatusCode, strings.TrimSpace(string(detail)))
		switch res.StatusCode {
		case http.StatusUnauthorized:
			return "unauthorized", cause
		case http.StatusForbidden:
			return "forbidden", cause
		case http.StatusNotFound:
			return "notFound", cause
		case http.StatusConflict:
			return "stateConflict", cause
		}
		var failure struct{ Code int }
		if json.Unmarshal(detail, &failure) == nil && failure.Code == codeNoGuestIP {
			return "noIP", cause
		}
		return "upstreamError", cause
	}
	if out == nil || res.StatusCode == http.StatusNoContent {
		return "", ""
	}
	if e := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out); e != nil {
		return "invalid", e.Error()
	}
	return "", ""
}

type entry struct{ ID, Path string }

type powerState struct {
	Power string `json:"power_state"`
}

func (c *Client) machine(ctx context.Context, item entry, running map[string]int) inventory.Machine {
	name := path.Base(strings.ReplaceAll(item.Path, "\\", "/"))
	name = strings.TrimSuffix(name, path.Ext(name))
	if name == "." || name == "" {
		name = item.ID
	}
	m := inventory.Machine{ID: item.ID, Path: item.Path, Name: name, File: name, Power: "unknown"}
	settings := readVMX(item.Path)
	if shown := displayName(settings); shown != "" {
		m.Name = shown
	}
	if running[item.Path] != 0 && c.fromFiles(&m, settings) {
		return m
	}
	route := "/api/vms/" + url.PathEscape(item.ID)
	var info struct {
		CPU    struct{ Processors *int }
		Memory *int
	}
	if c.get(ctx, route, &info) == "" {
		m.CPU = info.CPU.Processors
		m.Memory = info.Memory
	} else {
		m.Partial = true
	}
	var state powerState
	if c.get(ctx, route+"/power", &state) == "" && state.Power != "" {
		m.Power = state.Power
	} else {
		m.Partial = true
	}
	return m
}
func (c *Client) Read(ctx context.Context) ([]inventory.Machine, string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var list []entry
	if status := c.get(ctx, "/api/vms", &list); status != "" {
		return nil, status
	}
	if list == nil {
		return nil, "invalid"
	}
	seen := map[string]bool{}
	for _, v := range list {
		if v.ID == "" || seen[v.ID] || strings.ContainsAny(v.ID, "/\\") || v.ID == "." || v.ID == ".." {
			return nil, "invalid"
		}
		seen[v.ID] = true
	}
	var running map[string]int // empty for a vmrest elsewhere: only this computer's processes tell
	if c.Local() {
		running, _ = vmxProcesses() // unreadable: vmrest is asked, as for any other machine
	}
	rows := make([]inventory.Machine, len(list))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(4, len(list)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				rows[i] = c.machine(ctx, list[i], running)
			}
		}()
	}
	for i := range list {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	for _, m := range rows {
		if m.Partial {
			return rows, "partial"
		}
	}
	return rows, "connected"
}

// readVMX reads a machine's .vmx, or nil when it cannot be read here.
func readVMX(vmxPath string) *vmx.File {
	if !strings.EqualFold(path.Ext(strings.ReplaceAll(vmxPath, "\\", "/")), ".vmx") {
		return nil
	}
	raw, err := os.ReadFile(vmxPath)
	if err != nil || len(raw) > 1<<20 {
		return nil
	}
	return vmx.Parse(string(raw))
}

// displayName is the name Workstation shows, or "" when the file cannot be read here.
func displayName(settings *vmx.File) string {
	if settings == nil {
		return ""
	}
	name, _ := settings.Get("displayName")
	if strings.ContainsRune(name, utf8.RuneError) {
		return "" // an encoding that cannot be read here; nobody could type such a name to confirm
	}
	return strings.TrimSpace(name)
}

// SetCredentials changes the account used from the next request on. New already refused plain HTTP
// with an account to anything but this machine, and so does this.
func (c *Client) SetCredentials(user, password string) error {
	if !c.Local() {
		return errors.New("remote credentials require HTTPS")
	}
	c.account.Lock()
	defer c.account.Unlock()
	c.user, c.password = user, password
	return nil
}

// Local reports whether vmrest runs on this machine.
func (c *Client) Local() bool {
	u, err := url.Parse(c.base)
	return err == nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")
}

// Check asks vmrest for the list once without logging: status is "" when it answered, cause says why not.
func (c *Client) Check(ctx context.Context) (status, cause string) {
	var list []entry
	return c.fetch(ctx, c.http, "GET", "/api/vms", nil, &list)
}

// Ping asks vmrest for the list and returns why it did not answer, "" when it did.
func (c *Client) Ping(ctx context.Context) string {
	var list []entry
	return c.get(ctx, "/api/vms", &list)
}
