package peer

import (
	"sync"
	"time"
)

// Limit bounds how often each paired panel may ask for something: burst at once, then one more
// every interval.
type Limit struct {
	burst float64
	every time.Duration
	mu    sync.Mutex
	left  map[string]allowance
}

type allowance struct {
	n  float64
	at time.Time
}

func NewLimit(burst int, every time.Duration) *Limit {
	return &Limit{burst: float64(burst), every: every, left: map[string]allowance{}}
}

// Take says whether the panel with this ID may ask now, and counts it if so.
func (l *Limit) Take(id string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.left[id]
	if !ok {
		a = allowance{l.burst, now}
	}
	if passed := now.Sub(a.at); passed > 0 {
		a.n = min(l.burst, a.n+float64(passed)/float64(l.every))
	}
	a.at = now
	ok = a.n >= 1
	if ok {
		a.n--
	}
	l.left[id] = a
	return ok
}
