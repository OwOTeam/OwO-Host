package vmrestaccount

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"owohost/internal/i18n"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test binary stands in for vmrest -C, so no test ever touches the real account.
func TestMain(m *testing.M) {
	if out := os.Getenv("FAKE_VMREST_OUT"); out != "" {
		fakeVMRest(out)
		return
	}
	// The assertions here quote the Chinese wording, which also checks that it stays as it was.
	i18n.SetDefault("zh-CN")
	os.Exit(m.Run())
}

func fakeVMRest(out string) {
	in := bufio.NewReader(os.Stdin)
	ask := func(prompt string) string {
		fmt.Print(prompt)
		line, _ := in.ReadString('\n')
		return strings.TrimRight(line, "\r\n")
	}
	fmt.Println("vmrest 1.3.1 build-fake")
	user := ask("Username:")
	password := ask("New password:")
	again := ask("Retype new password:")
	if password != again {
		fmt.Println("passwords differ")
		os.Exit(1)
	}
	os.WriteFile(out, []byte(user+" "+password), 0o600)
	fmt.Println("Processing...\nCredential updated successfully")
}

func TestPasswordRules(t *testing.T) {
	if err := Valid("admin", "Probe-pw1x"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "Ab1-xyz", "Ab1-xyzxyzxyz", "probe-pw1x", "PROBE-PW1X", "Probe-pwxx", "Probepw12x", "Probe pw1!", "Probe-pw1中"} {
		if err := Valid("admin", bad); !errors.Is(err, ErrPassword) {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, bad := range []string{"", "a b", "名字", "a\nb"} {
		if err := Valid(bad, "Probe-pw1x"); !errors.Is(err, ErrUsername) {
			t.Errorf("accepted user %q", bad)
		}
	}
}

func TestCreateAnswersVMRest(t *testing.T) {
	out := filepath.Join(t.TempDir(), "account")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	env := append(os.Environ(), "FAKE_VMREST_OUT="+out)
	if err := Create(ctx, []string{self}, env, "panel", "Probe-pw1x"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(out); string(got) != "panel Probe-pw1x" {
		t.Fatalf("vmrest got %q", got)
	}
}

func TestSavedAccountGivesWayToTheCommandLine(t *testing.T) {
	s := Open(t.TempDir())
	if u, p := s.Effective("env", "envpw"); u != "env" || p != "envpw" {
		t.Fatal(u, p)
	}
	if err := s.Save("web", "Probe-pw1x", "env", "envpw"); err != nil {
		t.Fatal(err)
	}
	if u, p := s.Effective("env", "envpw"); u != "web" || p != "Probe-pw1x" {
		t.Fatal(u, p)
	}
	if u, p := s.Effective("env", "changed"); u != "env" || p != "changed" {
		t.Fatal("a command line change wins", u, p)
	}
}
