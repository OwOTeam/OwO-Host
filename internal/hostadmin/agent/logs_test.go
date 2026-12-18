package agent

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"owohost/internal/hostadmin"
	"owohost/internal/syslog"
)

func TestLogsUseFixedArgumentsAndCheckFilters(t *testing.T) {
	a, f, _ := newAgent(t)
	f.has["journalctl"] = true
	a.Paths.AptHistory = filepath.Join(t.TempDir(), "history.log")
	get := func(kind, query string) (any, error) {
		r := httptest.NewRequest("GET", "/v1/logs/"+kind+"?"+query, nil)
		r.SetPathValue("kind", kind)
		return a.logs(r)
	}
	f.answers["journalctl --no-pager --output=json --since=-7d --identifier=sshd --identifier=sshd-session --lines=20000"] =
		`{"__REALTIME_TIMESTAMP":"1","MESSAGE":"Failed password for root from 203.0.113.9 port 1 ssh2"}`
	out, err := get("ssh", "range=7d")
	if err != nil || out.(syslog.SSHReport).Failed != 1 {
		t.Fatalf("%v %v %v", out, err, f.calls)
	}
	if _, err := get("system", "range=1h&priority=3&unit=ssh.service&q=a.b%20(c)"); err != nil {
		t.Fatal(err)
	}
	last := f.calls[len(f.calls)-1]
	if last != `journalctl --no-pager --output=json --since=-1h --lines=1000 --priority=0..3 --unit=ssh.service --case-sensitive=false --grep=a\.b \(c\)` {
		t.Fatalf("system: %s", last)
	}
	get("kernel", "range=bogus")
	if last := f.calls[len(f.calls)-1]; !strings.Contains(last, "--since=-24h") || !strings.Contains(last, "--dmesg") {
		t.Fatalf("kernel: %s", last)
	}
	for _, query := range []string{"priority=9", "priority=x", "unit=../etc", "unit=a%20b", "unit=a%3Bb", "q=" + strings.Repeat("x", 101), "q=a%0Ab"} {
		if _, err := get("system", query); hostadmin.AsError(err) == nil || hostadmin.AsError(err).Code != "invalid" {
			t.Errorf("%s accepted: %v", query, err)
		}
	}
	os.WriteFile(a.Paths.AptHistory, []byte("Start-Date: 2026-12-17  02:53:10\nCommandline: apt-get clean\n"), 0o644)
	if out, err := get("packages", ""); err != nil || len(out.(map[string]any)["changes"].([]syslog.PackageChange)) != 1 {
		t.Fatalf("packages: %v %v", out, err)
	}
	if _, err := get("secrets", ""); hostadmin.AsError(err).Code != "notFound" {
		t.Fatal(err)
	}
}
