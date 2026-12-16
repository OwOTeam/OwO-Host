package netcfg

import (
	"os"
	"testing"
	"time"
)

func TestOnlyPrivateAndLoopbackAddresses(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::1", "10.0.0.5", "172.16.1.1", "192.168.1.10", "fd00::1"} {
		if !Allowed(ip) {
			t.Errorf("refused %s", ip)
		}
	}
	for _, ip := range []string{"0.0.0.0", "::", "8.8.8.8", "37.120.174.208", "169.254.1.1", "fe80::1", "host.lan", ""} {
		if Allowed(ip) {
			t.Errorf("accepted %s", ip)
		}
	}
	for _, a := range Candidates() {
		if !Allowed(a.IP) {
			t.Errorf("offered %s", a.IP)
		}
	}
}

func TestAutoPicksAnAllowedAddress(t *testing.T) {
	if got := Default(); !Allowed(got) {
		t.Fatal(got)
	}
}

func TestTrialIsKeptOrTakenBack(t *testing.T) {
	s := Open(t.TempDir())
	now := time.Now()
	effective := func(at time.Time) string { a, _ := s.Effective("127.0.0.1", 8780, at, nil); return a }

	if _, err := s.Try("192.168.1.10", 0, "127.0.0.1", 8780, now); err != nil {
		t.Fatal(err)
	}
	if got := effective(now); got != "192.168.1.10" {
		t.Fatal("the trial is used", got)
	}
	if got := effective(now.Add(ConfirmWithin + time.Second)); got != "127.0.0.1" {
		t.Fatal("an unconfirmed trial is taken back", got)
	}
	if err := s.Revert(); err != nil || s.Load() != nil {
		t.Fatal("reverting the first choice leaves none", err)
	}

	s.Try("192.168.1.10", 0, "127.0.0.1", 8780, now)
	if err := s.Confirm(); err != nil {
		t.Fatal(err)
	}
	if got := effective(now.Add(time.Hour)); got != "192.168.1.10" {
		t.Fatal("a confirmed choice stays", got)
	}
	// A second trial, then a third before confirming, still returns to the confirmed one.
	s.Try("192.168.1.11", 0, "127.0.0.1", 8780, now)
	s.Try("192.168.1.12", 0, "127.0.0.1", 8780, now)
	if err := s.Revert(); err != nil || s.Load().Address != "192.168.1.10" {
		t.Fatalf("%+v %v", s.Load(), err)
	}
}

func TestTheCommandLineWinsAndUnusableChoicesFallBack(t *testing.T) {
	s := Open(t.TempDir())
	now := time.Now()
	s.Try("192.168.1.10", 0, "127.0.0.1", 8780, now)
	s.Confirm()
	if got, _ := s.Effective("10.0.0.1", 8780, now, nil); got != "10.0.0.1" {
		t.Fatal("a changed -listen wins over an older choice", got)
	}
	if got, _ := s.Effective("127.0.0.1", 8780, now, func(string, int) bool { return false }); got != "127.0.0.1" {
		t.Fatal("an address this host no longer has falls back", got)
	}
}

func TestAPortIsTriedKeptAndTakenBackLikeAnAddress(t *testing.T) {
	s := Open(t.TempDir())
	now := time.Now()
	at := func(when time.Time, port int) (string, int) { return s.Effective("192.168.1.10", port, when, nil) }
	s.Try("192.168.1.10", 9443, "192.168.1.10", 8780, now)
	if a, p := at(now, 8780); a != "192.168.1.10" || p != 9443 {
		t.Fatal("the trial port is used", a, p)
	}
	if _, p := at(now.Add(ConfirmWithin+time.Second), 8780); p != 8780 {
		t.Fatal("an unconfirmed port goes back to -port", p)
	}
	s.Try("192.168.1.10", 9443, "192.168.1.10", 8780, now)
	s.Confirm()
	s.Try("192.168.1.10", 9555, "192.168.1.10", 8780, now)
	s.Revert()
	if _, p := at(now, 8780); p != 9443 {
		t.Fatal("reverting returns to the confirmed port", p)
	}
	if _, p := at(now, 8781); p != 8781 {
		t.Fatal("a changed -port wins", p)
	}
	// A choice saved before ports could be picked still counts.
	os.WriteFile(s.path, []byte(`{"address":"192.168.1.10","base":"auto"}`), 0o600)
	if a, p := s.Effective("auto", 8780, now, nil); a != "192.168.1.10" || p != 8780 {
		t.Fatal("old choice", a, p)
	}
}
