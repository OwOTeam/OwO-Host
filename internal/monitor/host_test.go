package monitor

import (
	"owohost/internal/host"
	"testing"
	"time"
)

func TestWindow(t *testing.T) {
	start := time.Now()
	history := []host.Point{}
	for i := range 160 {
		history = window(history, host.Point{At: start.Add(time.Duration(i) * 2 * time.Second)})
	}
	if len(history) != 151 || history[150].At.Sub(history[0].At) != 5*time.Minute {
		t.Fatal("wrong time window")
	}
	before := history[0]
	next := window(history, host.Point{At: start.Add(time.Hour)})
	if len(next) != 1 || history[0].At != before.At {
		t.Fatal("published history changed")
	}
}
