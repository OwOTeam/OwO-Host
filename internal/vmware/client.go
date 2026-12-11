package vmware

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"owovm/internal/inventory"
)

const Media = "application/vnd.vmware.vmw.rest-v1+json"

type Client struct {
	base, user, password string
	http                 *http.Client
}

func New(base, user, password string) (*Client, error) {
	u, e := url.Parse(base)
	if e != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid vmrest endpoint")
	}
	httpClient := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if u.Scheme == "unix" {
		if runtime.GOOS != "linux" || u.Host != "" || !filepath.IsAbs(u.Path) {
			return nil, errors.New("unix vmrest endpoint requires an absolute Linux socket path")
		}
		var dialer net.Dialer
		httpClient.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", u.Path)
		}}
		return &Client{"http://localhost", user, password, httpClient}, nil
	}
	if u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("invalid vmrest endpoint")
	}
	if u.Scheme == "http" && (user != "" || password != "") && u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1" {
		return nil, errors.New("remote credentials require HTTPS")
	}
	return &Client{strings.TrimRight(base, "/"), user, password, httpClient}, nil
}
func (c *Client) get(ctx context.Context, route string, out any) string {
	req, e := http.NewRequestWithContext(ctx, "GET", c.base+route, nil)
	if e != nil {
		return "invalid"
	}
	req.Header.Set("Accept", Media)
	if c.user != "" {
		req.SetBasicAuth(c.user, c.password)
	}
	res, e := c.http.Do(req)
	if e != nil {
		return "offline"
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401:
		return "unauthorized"
	case 403:
		return "forbidden"
	case 404:
		return "notFound"
	case 409:
		return "stateConflict"
	case 200:
	default:
		return "upstreamError"
	}
	if json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out) != nil {
		return "invalid"
	}
	return ""
}

type entry struct{ ID, Path string }

func (c *Client) machine(ctx context.Context, item entry) inventory.Machine {
	name := path.Base(strings.ReplaceAll(item.Path, "\\", "/"))
	name = strings.TrimSuffix(name, path.Ext(name))
	if name == "." || name == "" {
		name = item.ID
	}
	m := inventory.Machine{ID: item.ID, Path: item.Path, Name: name, Power: "unknown"}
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
	var state struct {
		Power string `json:"power_state"`
	}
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
	rows := make([]inventory.Machine, len(list))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(4, len(list)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				rows[i] = c.machine(ctx, list[i])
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
