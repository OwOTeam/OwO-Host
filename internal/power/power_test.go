package power

import (
	"context"
	"testing"

	"owohost/internal/inventory"
)

type fake struct {
	state   string
	applied []string
	block   chan struct{}
	entered chan struct{}
}

func (f *fake) PowerState(context.Context, string) (string, string) { return f.state, "" }
func (f *fake) Power(_ context.Context, _ inventory.Machine, action string) string {
	if f.block != nil {
		f.entered <- struct{}{}
		<-f.block
	}
	f.applied = append(f.applied, action)
	return ""
}

func TestRules(t *testing.T) {
	for _, tc := range []struct {
		name, vm, state, action, confirm, code string
		applied                                int
	}{
		{"start", "lab", "poweredOff", "on", "", "", 1},
		{"already on", "lab", "poweredOn", "on", "", "", 0},
		{"wrong state", "lab", "poweredOff", "restart", "", "stateConflict", 0},
		{"unknown action", "lab", "poweredOn", "delete", "", "invalidAction", 0},
		{"protected start", "prod", "poweredOff", "on", "", "", 1},
		{"protected without name", "prod", "poweredOn", "shutdown", "", "confirmRequired", 0},
		{"protected wrong name", "prod", "poweredOn", "off", "lab", "confirmRequired", 0},
		{"protected confirmed", "prod", "poweredOn", "shutdown", "prod", "", 1},
		{"pause", "lab", "poweredOn", "pause", "", "", 1},
		{"pause when off", "lab", "poweredOff", "pause", "", "stateConflict", 0},
		{"protected pause without name", "prod", "poweredOn", "pause", "", "confirmRequired", 0},
		{"protected resume needs no name", "prod", "paused", "unpause", "", "", 1},
		{"already running", "lab", "poweredOn", "unpause", "", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			driver := &fake{state: tc.state}
			code := New(driver, []string{"prod"}).Do(context.Background(), inventory.Machine{ID: "1", Name: tc.vm}, tc.action, tc.confirm)
			if code != tc.code || len(driver.applied) != tc.applied {
				t.Fatal(code, driver.applied)
			}
		})
	}
}

func TestOneOperationPerMachine(t *testing.T) {
	driver := &fake{state: "poweredOn", block: make(chan struct{}), entered: make(chan struct{})}
	service := New(driver, nil)
	m := inventory.Machine{ID: "1", Name: "lab"}
	done := make(chan string)
	go func() { done <- service.Do(context.Background(), m, "restart", "") }()
	<-driver.entered
	if code := service.Do(context.Background(), m, "off", ""); code != "busy" {
		t.Fatal(code)
	}
	close(driver.block)
	if code := <-done; code != "" {
		t.Fatal(code)
	}
}

// A machine renamed in Workstation keeps the protection given to its file name.
func TestProtectionFollowsTheFileNameToo(t *testing.T) {
	driver := &fake{state: "poweredOn"}
	s := New(driver, []string{"owo-vm-production"})
	m := inventory.Machine{ID: "1", Name: "Production", File: "owo-vm-production"}
	if code := s.Do(context.Background(), m, "shutdown", ""); code != "confirmRequired" {
		t.Fatal(code)
	}
	if code := s.Do(context.Background(), m, "shutdown", "Production"); code != "" {
		t.Fatal("the name shown is the one typed", code)
	}
}
