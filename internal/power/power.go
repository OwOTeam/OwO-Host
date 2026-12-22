// Package power decides whether a power operation may run, and runs one per machine at a time.
package power

import (
	"context"
	"slices"
	"sync"

	"owohost/internal/inventory"
)

// Driver reports and changes the real power state. Both methods return an error code, "" on success.
type Driver interface {
	PowerState(ctx context.Context, id string) (state, code string)
	Power(ctx context.Context, m inventory.Machine, action string) (code string)
}

type rule struct {
	from   []string // states the action may start from
	target string   // state that means there is nothing to do
}

var rules = map[string]rule{
	"on":       {[]string{"poweredOff", "suspended"}, "poweredOn"},
	"shutdown": {[]string{"poweredOn"}, "poweredOff"},
	"suspend":  {[]string{"poweredOn"}, "suspended"},
	"off":      {[]string{"poweredOn", "paused"}, "poweredOff"},
	"restart":  {[]string{"poweredOn"}, ""},
	"pause":    {[]string{"poweredOn"}, "paused"},
	"unpause":  {[]string{"paused"}, "poweredOn"},
}

type Service struct {
	driver    Driver
	protected []string
	busy      sync.Map // machine id
}

func New(driver Driver, protected []string) *Service {
	return &Service{driver: driver, protected: protected}
}

func (s *Service) Protected(name string) bool { return slices.Contains(s.protected, name) }

// ProtectedMachine checks both the name Workstation shows and the file name.
func (s *Service) ProtectedMachine(m inventory.Machine) bool {
	return s.Protected(m.Name) || (m.File != "" && s.Protected(m.File))
}

// Hold reserves a machine for one operation. ok is false while another operation, of any kind, holds it.
func (s *Service) Hold(id string) (release func(), ok bool) {
	if _, running := s.busy.LoadOrStore(id, true); running {
		return nil, false
	}
	return func() { s.busy.Delete(id) }, true
}

// Busy reports whether an operation holds the machine right now.
func (s *Service) Busy(id string) bool {
	_, held := s.busy.Load(id)
	return held
}

// Do requires the machine's name as confirmation before interrupting a protected machine.
func (s *Service) Do(ctx context.Context, m inventory.Machine, action, confirm string) string {
	r, known := rules[action]
	if !known {
		return "invalidAction"
	}
	// Starting or resuming interrupts nothing; everything else does.
	if action != "on" && action != "unpause" && s.ProtectedMachine(m) && confirm != m.Name {
		return "confirmRequired"
	}
	release, ok := s.Hold(m.ID)
	if !ok {
		return "busy"
	}
	defer release()
	state, code := s.driver.PowerState(ctx, m.ID)
	switch {
	case code != "":
		return code
	case state == r.target:
		return ""
	case !slices.Contains(r.from, state):
		return "stateConflict"
	}
	return s.driver.Power(ctx, m, action)
}
