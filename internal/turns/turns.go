// Package turns lets one caller at a time work on something that has a name, such as checking one
// account's password. Callers for the same name are served in the order they came; other names do
// not wait.
package turns

import (
	"context"
	"sync"
)

// Turns is ready to use as it is.
type Turns struct {
	mu   sync.Mutex
	list map[string]*turn
}

type turn struct {
	taken chan struct{}
	users int // who has the turn or waits for it; under Turns.mu
}

// Take waits for the turn of name. The caller calls done when finished, unless ctx ended first.
func (t *Turns) Take(ctx context.Context, name string) (done func(), err error) {
	t.mu.Lock()
	if t.list == nil {
		t.list = map[string]*turn{}
	}
	one := t.list[name]
	if one == nil {
		one = &turn{taken: make(chan struct{}, 1)}
		t.list[name] = one
	}
	one.users++
	t.mu.Unlock()
	leave := func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if one.users--; one.users == 0 {
			delete(t.list, name)
		}
	}
	select {
	case one.taken <- struct{}{}:
		return func() { <-one.taken; leave() }, nil
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
}
