package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"owohost/internal/alert"
	"owohost/internal/buzzer"
	"owohost/internal/host"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/monitor"
	"owohost/internal/overview"
	"owohost/internal/power"
	"owohost/internal/rgb"
	"owohost/internal/schedule"
	"owohost/internal/update"
)

func TestWhatExplainsAStoppedMachine(t *testing.T) {
	for _, tc := range []struct {
		kind, action, result string
		want                 bool
	}{
		{"power", "shutdown", "ok", true},
		{"power", "shutdown", "offline", true}, // the guest takes longer than the panel waits
		{"power", "shutdown", "stateConflict", false},
		{"vm", "revert", "ok", true},
		{"vm", "revert", "upstreamError", true},
		{"vm", "revert", "notFound", false},
		{"vm", "snapshot", "ok", false},
		{"network", "revert", "ok", false},
	} {
		if got := changedPower(journal.Entry{Kind: tc.kind, Action: tc.action, Result: tc.result}); got != tc.want {
			t.Errorf("%+v: %v", tc, got)
		}
	}
}

// source answers with one running machine, or with why it cannot be read.
type source struct{ status string }

func (s *source) Read(context.Context) ([]inventory.Machine, string) {
	return []inventory.Machine{{ID: "1", Name: "prod", Power: "poweredOn"}}, s.status
}

// A host without VMware Workstation is a normal setup; one whose vmrest does not answer is not.
func TestAMissingWorkstationIsNoProblem(t *testing.T) {
	vmrest, missing := &source{"connected"}, false
	machines := inventory.New("vmware", vmrest)
	operations := power.New(nil, nil)
	read := alertInputs(machines, operations, func() bool { return missing }, monitor.New(host.Identity{}), nil, nil,
		journal.Open(""), update.New(update.Options{}), nil, nil, func() []alert.Peer { return nil }, func() *alert.DNS { return nil })
	inputs := func(status string) alert.Inputs {
		vmrest.status = status
		machines.Refresh(context.Background())
		return read(time.Now())
	}
	release, _ := operations.Hold("1")
	if in := inputs("connected"); in.InventoryStatus != "connected" || len(in.Machines) != 1 || !in.Machines[0].Busy || in.Volumes != nil {
		t.Fatalf("%+v", in)
	}
	release()
	inputs("offline") // one unanswered read keeps the last state
	if in := inputs("offline"); in.InventoryStatus != "offline" || in.Machines[0].Busy {
		t.Fatalf("%+v", in)
	}
	missing = true
	if in := inputs("offline"); in.InventoryStatus != "unconfigured" || len(in.Machines) != 0 {
		t.Fatalf("%+v", in)
	}
	if in := inputs("connected"); in.InventoryStatus != "connected" || len(in.Machines) != 1 {
		t.Fatalf("what answers is there, wherever its program is: %+v", in)
	}
}

func TestDamagedSettingsAreSetAside(t *testing.T) {
	dir := t.TempDir()
	for name, open := range map[string]func() error{
		"rgb.json": func() error {
			_, err := openOrSetAside(dir, "rgb.json", func() (*rgb.Manager, error) { return openLights("", dir) })
			return err
		},
		"buzzer.json": func() error {
			_, err := openOrSetAside(dir, "buzzer.json", func() (*buzzer.Manager, error) { return buzzer.Open(dir, nil) })
			return err
		},
		"schedules.json": func() error {
			_, err := openOrSetAside(dir, "schedules.json", func() (*schedule.Store, error) { return schedule.Open(dir, nil) })
			return err
		},
		"overview.json": func() error {
			_, err := openOrSetAside(dir, "overview.json", func() (*overview.Store, error) { return overview.Open(dir) })
			return err
		},
	} {
		os.WriteFile(filepath.Join(dir, name), []byte(`{"half`), 0o600)
		if err := open(); err != nil {
			t.Errorf("%s keeps the panel from starting: %v", name, err)
		}
		if raw, err := os.ReadFile(filepath.Join(dir, name+".damaged")); err != nil || string(raw) != `{"half` {
			t.Errorf("%s was not kept: %q %v", name, raw, err)
		}
	}
}
