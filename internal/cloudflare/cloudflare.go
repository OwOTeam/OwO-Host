// Package cloudflare speaks Cloudflare's API v4 for the ddns package.
package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"owohost/internal/ddns"
)

const (
	endpoint = "https://api.cloudflare.com/client/v4"
	maxPages = 20
	// directTTL is for records that point straight at the host, so a new address spreads within a
	// minute. Proxied records must use 1, "automatic".
	directTTL = 60

	badHeader = 6003 // "Invalid request headers": not shaped like a token
	badToken  = 9109 // "Invalid access token"
)

// Client implements ddns.Provider. Base is replaced in tests.
type Client struct {
	Base string
	HTTP *http.Client
}

func New() *Client {
	return &Client{Base: endpoint, HTTP: &http.Client{
		Timeout: 20 * time.Second,
		// The API never redirects; following one would take the token along.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type answer struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Result json.RawMessage `json:"result"`
	Info   struct {
		TotalPages int `json:"total_pages"`
	} `json:"result_info"`
}

type record struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied *bool  `json:"proxied,omitempty"`
	TTL     int    `json:"ttl,omitempty"`
}

// call sends one request and decodes its result. It returns the number of pages there are.
func (c *Client) call(ctx context.Context, token, method, path string, body, result any) (int, error) {
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		payload = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, payload)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			err = wrapped.Err // without the address, which says nothing to the reader
		}
		return 0, &ddns.Error{Code: ddns.CodeOffline, Detail: err.Error()}
	}
	defer res.Body.Close()
	var a answer
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&a); err != nil {
		return 0, &ddns.Error{Code: statusCode(res.StatusCode), Detail: "HTTP " + strconv.Itoa(res.StatusCode)}
	}
	if !a.Success {
		var words []string
		code := statusCode(res.StatusCode)
		for _, e := range a.Errors {
			words = append(words, e.Message+" ("+strconv.Itoa(e.Code)+")")
			// A wrong token is answered with 400 or 403, not 401.
			if e.Code == badHeader || e.Code == badToken {
				code = ddns.CodeTokenRejected
			}
		}
		return 0, &ddns.Error{Code: code, Detail: strings.Join(words, "; ")}
	}
	if result != nil {
		if err := json.Unmarshal(a.Result, result); err != nil {
			return 0, &ddns.Error{Code: ddns.CodeProvider, Detail: "unexpected answer"}
		}
	}
	return a.Info.TotalPages, nil
}

func statusCode(status int) string {
	switch status {
	case http.StatusUnauthorized:
		return ddns.CodeTokenRejected
	case http.StatusForbidden:
		return ddns.CodeNoPermission
	case http.StatusTooManyRequests:
		return ddns.CodeRateLimited
	}
	return ddns.CodeProvider
}

func (c *Client) Zones(ctx context.Context, token string) ([]ddns.Zone, error) {
	zones := []ddns.Zone{}
	for page := 1; page <= maxPages; page++ {
		var found []ddns.Zone
		pages, err := c.call(ctx, token, http.MethodGet, "/zones?per_page=50&page="+strconv.Itoa(page), nil, &found)
		if err != nil {
			return nil, err
		}
		zones = append(zones, found...)
		if page >= pages {
			break
		}
	}
	return zones, nil
}

func (c *Client) List(ctx context.Context, token, zoneID string) ([]ddns.Record, error) {
	out := []ddns.Record{}
	for page := 1; page <= maxPages; page++ {
		var found []record
		pages, err := c.call(ctx, token, http.MethodGet, records(zoneID)+"?per_page=100&page="+strconv.Itoa(page), nil, &found)
		if err != nil {
			return nil, err
		}
		for _, r := range found {
			if r.Type != "A" && r.Type != "AAAA" {
				continue
			}
			out = append(out, ddns.Record{ID: r.ID, Type: r.Type, Name: r.Name, Content: r.Content, Proxied: r.Proxied != nil && *r.Proxied})
		}
		if page >= pages {
			break
		}
	}
	return out, nil
}

func (c *Client) Find(ctx context.Context, token, zoneID, kind, name string) ([]ddns.Record, error) {
	query := url.Values{"type": {kind}, "name.exact": {name}}
	var found []record
	if _, err := c.call(ctx, token, http.MethodGet, records(zoneID)+"?"+query.Encode(), nil, &found); err != nil {
		return nil, err
	}
	out := []ddns.Record{}
	for _, r := range found {
		// An answer that ignored the filter would look like "no such record" and lead to a second one.
		if r.Type != kind || !strings.EqualFold(r.Name, name) {
			return nil, &ddns.Error{Code: ddns.CodeProvider, Detail: "unexpected answer"}
		}
		out = append(out, ddns.Record{ID: r.ID, Type: r.Type, Name: r.Name, Content: r.Content, Proxied: r.Proxied != nil && *r.Proxied})
	}
	return out, nil
}

func (c *Client) Create(ctx context.Context, token, zoneID string, r ddns.Record) error {
	ttl := directTTL
	if r.Proxied {
		ttl = 1
	}
	_, err := c.call(ctx, token, http.MethodPost, records(zoneID), record{Type: r.Type, Name: r.Name, Content: r.Content, Proxied: &r.Proxied, TTL: ttl}, nil)
	return err
}

func (c *Client) Update(ctx context.Context, token, zoneID string, r ddns.Record, proxied *bool) error {
	_, err := c.call(ctx, token, http.MethodPatch, records(zoneID)+"/"+url.PathEscape(r.ID), record{Type: r.Type, Name: r.Name, Content: r.Content, Proxied: proxied}, nil)
	return err
}

func records(zoneID string) string { return "/zones/" + url.PathEscape(zoneID) + "/dns_records" }
