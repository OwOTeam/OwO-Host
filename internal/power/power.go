// Package power decides whether a power operation may run, and runs one per machine at a time.
package power

import (
	"context"
	"slices"
	"sync"

	"owovm/internal/inventory"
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

// Do requires the machine's name as confirmation before interrupting a protected machine.
func (s *Service) Do(ctx context.Context, m inventory.Machine, action, confirm string) string {
	r, known := rules[action]
	if !known {
		return "invalidAction"
	}
	if action != "on" && s.Protected(m.Name) && confirm != m.Name {
		return "confirmRequired"
	}
	if _, running := s.busy.LoadOrStore(m.ID, true); running {
		return "busy"
	}
	defer s.busy.Delete(m.ID)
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
