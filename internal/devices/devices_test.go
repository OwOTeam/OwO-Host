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

func TestUSBChangesSkipTheFirstListAndPairPorts(t *testing.T) {
	m := New()
	var heard []Change
	m.OnUSB = func(c Change) { heard = append(heard, c) }
	stick := Device{ID: "1-2", VendorID: "0781", ProductID: "5581", Name: "Ultra"}
	hub := Device{ID: "usb1"}
	m.publish("usb", []Device{hub, stick}, nil)
	if start, got := m.Changes(0); len(got) != 0 || len(heard) != 0 || start == 0 {
		t.Fatalf("first list announced: %+v", got)
	}
	start, _ := m.Changes(0)
	m.publish("usb", []Device{hub}, fs.ErrPermission) // an unreadable scan is no change
	other := Device{ID: "1-2", VendorID: "0951", ProductID: "1666", Name: "DataTraveler"}
	m.publish("usb", []Device{hub, other}, nil)
	latest, got := m.Changes(start)
	if len(got) != 2 || got[0].Kind != "added" || got[0].Device.Name != "DataTraveler" || got[1].Kind != "removed" || got[1].Device.Name != "Ultra" {
		t.Fatalf("a different stick in the same port: %+v", got)
	}
	if latest != got[1].Seq || len(heard) != 2 {
		t.Fatalf("latest %d, heard %d", latest, len(heard))
	}
	if _, again := m.Changes(latest); len(again) != 0 {
		t.Fatal("changes after the newest number")
	}
	m.publish("pci", []Device{{ID: "0000:00:02.0"}}, nil)
	if _, none := m.Changes(latest); len(none) != 0 {
		t.Fatal("PCI scans count as USB changes")
	}
}

func TestUSBChangesKeepOnlyTheRecentOnes(t *testing.T) {
	m := New()
	m.publish("usb", []Device{}, nil)
	start, _ := m.Changes(0)
	for i := 0; i < keepChanges; i++ {
		m.publish("usb", []Device{{ID: "1-1"}}, nil)
		m.publish("usb", []Device{}, nil)
	}
	_, got := m.Changes(start)
	if len(got) != keepChanges || got[0].Seq != start+keepChanges+1 {
		t.Fatalf("kept %d, first %d", len(got), got[0].Seq)
	}
}
