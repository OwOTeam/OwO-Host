package peer

import (
	"testing"
	"time"
)

func TestLimitAllowsABurstThenASteadyRate(t *testing.T) {
	l := NewLimit(3, 10*time.Second)
	now := time.Now()
	count := func(id string, at time.Time) (n int) {
		for range 10 {
			if l.Take(id, at) {
				n++
			}
		}
		return n
	}
	if got := count("a", now); got != 3 {
		t.Fatalf("at once: %d", got)
	}
	if got := count("b", now); got != 3 {
		t.Fatalf("another panel has its own allowance: %d", got)
	}
	if got := count("a", now.Add(9*time.Second)); got != 0 {
		t.Fatalf("too early: %d", got)
	}
	if got := count("a", now.Add(20*time.Second)); got != 2 {
		t.Fatalf("after two intervals: %d", got)
	}
	if got := count("a", now.Add(time.Hour)); got != 3 {
		t.Fatalf("never more than the burst: %d", got)
	}
}
