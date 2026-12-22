package main

import (
	"context"
	"sync/atomic"
	"time"

	"owohost/internal/alert"
	"owohost/internal/hostadmin"
)

// dnsWatch asks the privileged helper once a minute how the internal DNS does, for the alerts.
type dnsWatch struct {
	helper *hostadmin.Client
	state  atomic.Pointer[alert.DNS]
}

func (w *dnsWatch) last() *alert.DNS { return w.state.Load() }

func (w *dnsWatch) run(ctx context.Context) {
	for ctx.Err() == nil {
		w.state.Store(w.read(ctx))
		select {
		case <-ctx.Done():
		case <-time.After(time.Minute):
		}
	}
}

// read is nil when the helper does not answer or has no DNS to offer (Windows, sign-in only).
func (w *dnsWatch) read(ctx context.Context) *alert.DNS {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var view struct {
		Enabled bool
		Health  struct{ Answers, Upstream bool }
	}
	if w.helper.Get(ctx, "/dns", &view) != nil {
		return nil
	}
	return &alert.DNS{Enabled: view.Enabled, Answers: view.Health.Answers, Upstream: view.Health.Upstream}
}
