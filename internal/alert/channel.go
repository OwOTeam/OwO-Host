package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"owohost/internal/i18n"
	"strings"
	"time"
)

// A channel is one webhook. Robot webhooks carry their key in the address, so the address is a
// secret: it is never shown, logged or put in an error message.
type Channel struct {
	Format string
	URL    string
}

var formats = []string{"json", "text", "wecom", "dingtalk", "feishu", "slack", "discord"}

// ParseChannel reads "format=https://…" or just "https://…" (json).
func ParseChannel(spec string) (Channel, error) {
	format, address := "json", strings.TrimSpace(spec)
	if f, rest, ok := strings.Cut(address, "="); ok && !strings.Contains(f, "/") && !strings.Contains(f, ":") {
		format, address = strings.ToLower(f), rest
	}
	known := false
	for _, f := range formats {
		known = known || f == format
	}
	if !known {
		return Channel{}, i18n.Errorf("unknown format %q; available: %s", format, strings.Join(formats, " "))
	}
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return Channel{}, i18n.Errorf("the webhook address must be a full URL starting with http:// or https://")
	}
	return Channel{Format: format, URL: address}, nil
}

// ParseChannels reads a whitespace separated list, as the environment variable holds it.
func ParseChannels(list string) (channels []Channel, problems []error) {
	for _, spec := range strings.Fields(list) {
		c, err := ParseChannel(spec)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		channels = append(channels, c)
	}
	return
}

// Label is safe to show: the format and the host, nothing that works as a key.
func (c Channel) Label() string {
	u, _ := url.Parse(c.URL)
	return c.Format + " · " + u.Hostname()
}

var severityName = map[Severity]i18n.Message{Critical: i18n.M("Critical"), Warning: i18n.M("Warning"), Info: i18n.M("Info")}

// text is the one message every chat style shares. The "OwO! Host" prefix doubles as the keyword
// DingTalk robots can be set to require.
func text(host string, e Event) string {
	head := i18n.T("OwO! Host alert")
	switch e.Kind {
	case "resolved":
		head = i18n.T("OwO! Host resolved")
	case Notice:
		head = i18n.T("OwO! Host notice")
	}
	if host != "" {
		head += " · " + host
	}
	return fmt.Sprintf("%s\n[%s] %s\n%s\n%s", head, severityName[e.Severity].String(), e.Title, e.Detail, e.At.Local().Format("2006-01-02 15:04:05"))
}

// Body renders an event the way this channel's service expects it.
func (c Channel) Body(host string, e Event) (contentType string, body []byte) {
	msg := text(host, e)
	var v any
	switch c.Format {
	case "text":
		return "text/plain; charset=utf-8", []byte(msg)
	case "wecom", "dingtalk":
		v = map[string]any{"msgtype": "text", "text": map[string]string{"content": msg}}
	case "feishu":
		v = map[string]any{"msg_type": "text", "content": map[string]string{"text": msg}}
	case "slack":
		v = map[string]string{"text": msg}
	case "discord":
		v = map[string]string{"content": msg}
	default:
		v = map[string]any{
			"schemaVersion": 1, "event": e.Kind, "key": e.Key, "severity": e.Severity,
			"title": e.Title, "detail": e.Detail, "time": e.At.UTC().Format(time.RFC3339), "host": host,
		}
	}
	raw, _ := json.Marshal(v)
	return "application/json", raw
}

// Send posts the event once. Some chat services answer 200 and report failure in the body.
func (c Channel) Send(ctx context.Context, client *http.Client, host string, e Event) error {
	contentType, body := c.Body(host, e)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return i18n.Errorf("the address cannot be used")
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", "owohost-alert")
	res, err := client.Do(req)
	if err != nil {
		return safeError(err)
	}
	defer res.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return i18n.Errorf("the other side returned HTTP %d", res.StatusCode)
	}
	var reply struct {
		ErrCode *int   `json:"errcode"`
		Code    *int   `json:"code"`
		ErrMsg  string `json:"errmsg"`
		Msg     string `json:"msg"`
	}
	if json.Unmarshal(answer, &reply) == nil {
		for _, code := range []*int{reply.ErrCode, reply.Code} {
			if code != nil && *code != 0 {
				return i18n.Errorf("the other side rejected the message (%d): %s", *code, firstNonEmpty(reply.ErrMsg, reply.Msg))
			}
		}
	}
	return nil
}

func firstNonEmpty(items ...string) string {
	for _, s := range items {
		if s != "" {
			return s
		}
	}
	return i18n.T("no reason given")
}

// safeError drops the request address that net/http puts into its errors.
func safeError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return i18n.Errorf("the connection timed out")
	}
	return i18n.Errorf("cannot deliver: %w", err)
}
