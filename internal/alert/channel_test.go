package alert

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseChannel(t *testing.T) {
	for spec, want := range map[string]Channel{
		"https://hooks.example/x":                      {"json", "https://hooks.example/x"},
		"wecom=https://qyapi.weixin.qq.com/send?key=k": {"wecom", "https://qyapi.weixin.qq.com/send?key=k"},
		"FEISHU=https://open.feishu.cn/hook/abc":       {"feishu", "https://open.feishu.cn/hook/abc"},
		"text=http://192.168.0.5:8080/owohost":         {"text", "http://192.168.0.5:8080/owohost"},
		" slack=https://hooks.slack.com/a=b ":          {"slack", "https://hooks.slack.com/a=b"},
	} {
		got, err := ParseChannel(spec)
		if err != nil || got != want {
			t.Errorf("%q: %+v %v", spec, got, err)
		}
	}
	for _, bad := range []string{"", "telegram=https://x", "ftp://x", "wecom=not a url", "https://", "wecom=", "json=javascript:alert(1)"} {
		if _, err := ParseChannel(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	list, problems := ParseChannels("wecom=https://a.example/k  bogus=https://b.example  https://c.example/x\nfeishu=https://d.example/y")
	if len(list) != 3 || len(problems) != 1 {
		t.Fatalf("%v %v", list, problems)
	}
}

func TestLabelNeverShowsTheKey(t *testing.T) {
	c, _ := ParseChannel("wecom=https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=SECRET-KEY")
	if strings.Contains(c.Label(), "SECRET") || c.Label() != "wecom · qyapi.weixin.qq.com" {
		t.Fatalf("%q", c.Label())
	}
}

var sample = Event{
	Alert: Alert{Key: "vm:1", Severity: Critical, Title: "虚拟机 prod 意外停止", Detail: "当前状态：已关机。"},
	Kind:  "firing", At: time.Date(2026, 12, 11, 22, 0, 0, 0, time.UTC),
}

func TestBodiesMatchEachService(t *testing.T) {
	decode := func(c Channel) map[string]any {
		contentType, raw := c.Body("debian", sample)
		var v map[string]any
		if contentType != "application/json" || json.Unmarshal(raw, &v) != nil {
			t.Fatalf("%s: %s %s", c.Format, contentType, raw)
		}
		return v
	}
	for _, format := range []string{"wecom", "dingtalk"} {
		v := decode(Channel{Format: format})
		content := v["text"].(map[string]any)["content"].(string)
		if v["msgtype"] != "text" || !strings.Contains(content, "OwO! Host") || !strings.Contains(content, "虚拟机 prod 意外停止") || !strings.Contains(content, "[严重]") || !strings.Contains(content, "debian") {
			t.Errorf("%s: %v", format, v)
		}
	}
	if v := decode(Channel{Format: "feishu"}); v["msg_type"] != "text" || !strings.Contains(v["content"].(map[string]any)["text"].(string), "意外停止") {
		t.Errorf("%v", v)
	}
	if v := decode(Channel{Format: "slack"}); !strings.Contains(v["text"].(string), "意外停止") {
		t.Errorf("%v", v)
	}
	if v := decode(Channel{Format: "discord"}); !strings.Contains(v["content"].(string), "意外停止") {
		t.Errorf("%v", v)
	}
	v := decode(Channel{Format: "json"})
	if v["event"] != "firing" || v["severity"] != "critical" || v["key"] != "vm:1" || v["host"] != "debian" || v["time"] != "2026-12-11T22:00:00Z" || v["schemaVersion"] != float64(1) {
		t.Errorf("%v", v)
	}
	contentType, raw := Channel{Format: "text"}.Body("", sample)
	if !strings.HasPrefix(contentType, "text/plain") || !strings.Contains(string(raw), "OwO! Host 告警") {
		t.Errorf("%s %s", contentType, raw)
	}
	resolved := sample
	resolved.Kind = "resolved"
	if _, raw := (Channel{Format: "text"}).Body("", resolved); !strings.Contains(string(raw), "OwO! Host 恢复") {
		t.Errorf("%s", raw)
	}
}

func TestSendReportsTheOtherSidesAnswer(t *testing.T) {
	var mu sync.Mutex
	var got []string
	answer := func(status int, body string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			mu.Lock()
			got = append(got, r.Method+" "+r.Header.Get("Content-Type")+" "+string(raw))
			mu.Unlock()
			w.WriteHeader(status)
			io.WriteString(w, body)
		}))
	}
	client := &http.Client{Timeout: 2 * time.Second}
	ctx := context.Background()
	for name, c := range map[string]struct {
		status  int
		body    string
		wantErr string
	}{
		"ok":                 {200, "ok", ""},
		"wecom ok":           {200, `{"errcode":0,"errmsg":"ok"}`, ""},
		"server error":       {500, "boom", "HTTP 500"},
		"wecom rejects":      {200, `{"errcode":93000,"errmsg":"invalid webhook url"}`, "93000"},
		"feishu rejects":     {200, `{"code":19002,"msg":"params error"}`, "19002"},
		"unauthorised":       {401, "", "HTTP 401"},
		"empty body is fine": {204, "", ""},
	} {
		srv := answer(c.status, c.body)
		err := Channel{Format: "json", URL: srv.URL + "/hook/SECRET-KEY"}.Send(ctx, client, "h", sample)
		srv.Close()
		switch {
		case c.wantErr == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "SECRET-KEY") {
			t.Errorf("%s: the error leaks the address: %v", name, err)
		}
	}
	if len(got) != 7 || !strings.HasPrefix(got[0], "POST application/json {") {
		t.Fatalf("%v", got)
	}
}

func TestSendErrorsNeverContainTheAddress(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	address := srv.URL + "/hook/SECRET-KEY"
	srv.Close() // nothing listens any more
	err := Channel{Format: "json", URL: address}.Send(context.Background(), &http.Client{Timeout: time.Second}, "h", sample)
	// The host and port may appear (the page shows the host anyway); the path and query, where keys live, may not.
	if err == nil || strings.Contains(err.Error(), "SECRET-KEY") || strings.Contains(err.Error(), "/hook") {
		t.Fatalf("%v", err)
	}
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer slow.Close()
	err = Channel{Format: "json", URL: slow.URL + "/SECRET-KEY"}.Send(context.Background(), &http.Client{Timeout: 50 * time.Millisecond}, "h", sample)
	if err == nil || strings.Contains(err.Error(), "SECRET-KEY") {
		t.Fatalf("%v", err)
	}
}
