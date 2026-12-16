package hostadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
)

// Codes for a helper that cannot answer.
const (
	CodeOff = "agentOff" // not running
	CodeOld = "agentOld" // runs a version without this operation; it needs a restart
)

// Client is the panel's side of the helper's socket.
type Client struct{ http *http.Client }

func NewClient(socket string) *Client {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
		if err != nil {
			return nil, err
		}
		if err := trusted(c); err != nil {
			c.Close()
			return nil, err
		}
		return c, nil
	}
	return &Client{&http.Client{Transport: &http.Transport{DialContext: dial}}}
}

// Do sends one request; path starts after /v1. An unreachable helper, or one that does not know the
// operation, answers with a code like any other failure.
func (c *Client) Do(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://owohost-admin/v1"+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return http.StatusServiceUnavailable, refusal(CodeOff), err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err == nil && res.StatusCode == http.StatusNotFound && !json.Valid(data) {
		return http.StatusServiceUnavailable, refusal(CodeOld), nil
	}
	return res.StatusCode, data, err
}

func refusal(code string) []byte { return []byte(`{"error":"` + code + `"}`) }

// Get reads one operation into v. Failures are *Error.
func (c *Client) Get(ctx context.Context, path string, v any) error {
	status, data, err := c.Do(ctx, http.MethodGet, path, nil)
	if status == http.StatusOK && err == nil {
		return json.Unmarshal(data, v)
	}
	e := &Error{Status: status}
	if json.Unmarshal(data, e) != nil || e.Code == "" {
		e.Code = "failed"
	}
	return e
}
