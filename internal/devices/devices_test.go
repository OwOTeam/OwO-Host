package devices

import (
	"context"
	"io/fs"
	"sync/atomic"
	"testing"
	"time"
)

func until(t *testing.T, m *Monitor, match func(Group) bool) Group {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		s, ch := m.View()
		if match(s.USB) {
			return s.USB
		}
		select {
		case <-ch:
		case <-deadline:
			t.Fatalf("waiting for USB state; got %+v", s.USB)
		}
	}
}
func TestPlugUnplugAndPermissions(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var stage atomic.Int32
	read := func(ctx context.Context, bus string) ([]Device, error) {
		switch stage.Load() {
		case 0, 3:
			return []Device{}, nil
		case 1:
			return []Device{{ID: "port-1", Bus: "USB", Permission: true}}, nil
		default:
			return nil, fs.ErrPermission
		}
	}
	m := New()
	go m.watch(ctx, "usb", read, 10*time.Millisecond, time.Second)
	until(t, m, func(g Group) bool { return g.Status == "ready" && len(g.Rows) == 0 })
	stage.Store(1)
	added := until(t, m, func(g Group) bool { return g.Status == "partial" && len(g.Rows) == 1 })
	stage.Store(2)
	stale := until(t, m, func(g Group) bool { return g.Status == "denied" })
	if len(stale.Rows) != 1 || !stale.Updated.Equal(*added.Updated) {
		t.Fatal("lost last readable list")
	}
	stage.Store(3)
	until(t, m, func(g Group) bool { return g.Status == "ready" && len(g.Rows) == 0 })
}
func TestSlowBusDoesNotOverlap(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	release := make(chan struct{})
	defer close(release)
	var calls atomic.Int32
	m := New()
	go m.watch(ctx, "usb", func(context.Context, string) ([]Device, error) { calls.Add(1); <-release; return nil, nil }, time.Millisecond, 10*time.Millisecond)
	until(t, m, func(g Group) bool { return g.Status == "timeout" })
	m.publish("pci", []Device{{ID: "pci-1"}}, nil)
	s, _ := m.View()
	if s.PCI.Status != "ready" || calls.Load() != 1 {
		t.Fatal("bus isolation failed")
	}
}
