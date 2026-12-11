package host

import (
	"testing"
	"time"
)

func TestRate(t *testing.T) {
	now := time.Now()
	b := baseline{now, 100, 12}
	if r := b.rate(baseline{now.Add(-2 * time.Second), 80, 4}); r == nil || r.Rx != 10 || r.Tx != 4 {
		t.Fatal(r)
	}
	for _, prev := range []baseline{{}, {now, 100, 12}, {now.Add(-time.Second), 101, 12}} {
		if b.rate(prev) != nil {
			t.Fatal("expected a fresh baseline")
		}
	}
}
