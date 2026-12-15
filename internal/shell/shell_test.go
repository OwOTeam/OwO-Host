package shell

import (
	"strings"
	"testing"
)

func TestEnvDropsThePanelsSecrets(t *testing.T) {
	t.Setenv("OWOHOST_VMREST_PASSWORD", "hunter2")
	t.Setenv("owohost_alert_webhooks", "text=https://example.com/key")
	t.Setenv("OWOVM_VMREST_PASSWORD", "from-before-the-rename")
	t.Setenv("TERM", "dumb")
	env := strings.Join(Env(), "\n")
	if strings.Contains(env, "hunter2") || strings.Contains(env, "example.com/key") || strings.Contains(env, "from-before-the-rename") {
		t.Fatal("the panel's settings must not reach a terminal")
	}
	if !strings.Contains(env, "TERM=xterm-256color") || strings.Contains(env, "TERM=dumb") {
		t.Fatal("a terminal needs TERM for colours")
	}
}

func TestDetectFindsAShell(t *testing.T) {
	found := Detect()
	if len(found) == 0 {
		t.Fatal("no shell found")
	}
	for _, p := range found {
		if !strings.HasPrefix(p.ID, "local:") || !executable(p.Path) {
			t.Fatalf("bad entry %+v", p)
		}
	}
}

func TestCustomNeedsAnAbsoluteExistingFile(t *testing.T) {
	if Custom("bash") || Custom(t.TempDir()) {
		t.Fatal("relative paths and folders are refused")
	}
}
