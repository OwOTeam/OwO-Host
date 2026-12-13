package netcfg

import (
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

func TestAutoStaysOnTheLoopbackWithoutAPassword(t *testing.T) {
	if got := Default(false); got != "127.0.0.1" {
		t.Fatal(got)
	}
	if got := Default(true); !Allowed(got) {
		t.Fatal(got)
	}
}

func TestTrialIsKeptOrTakenBack(t *testing.T) {
	s := Open(t.TempDir())
	now := time.Now()
	effective := func(at time.Time) string { return s.Effective("127.0.0.1", true, at, nil) }

	if _, err := s.Try("192.168.1.10", "127.0.0.1", now); err != nil {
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

	s.Try("192.168.1.10", "127.0.0.1", now)
	if err := s.Confirm(); err != nil {
		t.Fatal(err)
	}
	if got := effective(now.Add(time.Hour)); got != "192.168.1.10" {
		t.Fatal("a confirmed choice stays", got)
	}
	// A second trial, then a third before confirming, still returns to the confirmed one.
	s.Try("192.168.1.11", "127.0.0.1", now)
	s.Try("192.168.1.12", "127.0.0.1", now)
	if err := s.Revert(); err != nil || s.Load().Address != "192.168.1.10" {
		t.Fatalf("%+v %v", s.Load(), err)
	}
}

func TestTheCommandLineWinsAndUnusableChoicesFallBack(t *testing.T) {
	s := Open(t.TempDir())
	now := time.Now()
	s.Try("192.168.1.10", "127.0.0.1", now)
	s.Confirm()
	if got := s.Effective("10.0.0.1", true, now, nil); got != "10.0.0.1" {
		t.Fatal("a changed -listen wins over an older choice", got)
	}
	if got := s.Effective("127.0.0.1", false, now, nil); got != "127.0.0.1" {
		t.Fatal("no password, no LAN", got)
	}
	if got := s.Effective("127.0.0.1", true, now, func(string) bool { return false }); got != "127.0.0.1" {
		t.Fatal("an address this host no longer has falls back", got)
	}
}
