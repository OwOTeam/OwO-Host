package sysauth

import (
	"testing"
	"time"
)

func TestTheMarkChangesOnlyWithThePassword(t *testing.T) {
	var c changes
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	first := c.mark("alice", now, 5000)
	if first == "" {
		t.Fatal("no mark")
	}
	// Whole seconds: the same moment may seem a second earlier or later.
	for _, d := range []uint32{15, 14, 16, 3600, 3601, 3599} {
		if got := c.mark("alice", now.Add(time.Duration(d)*time.Second), 5000+d); got != first {
			t.Fatalf("after %d s: %q, was %q", d, got, first)
		}
	}
	for _, d := range []uint32{14, 16} { // read around the turn of a second
		if got := c.mark("alice", now.Add(15*time.Second), 5000+d); got != first {
			t.Fatalf("%q, was %q", got, first)
		}
	}
	if c.mark("alice", now.Add(time.Hour), 0) != "" {
		t.Fatal("an age of 0 says nothing")
	}
	if got := c.mark("alice", now.Add(time.Hour), 7); got == first || got == "" {
		t.Fatalf("a new password: %q", got)
	}
}
