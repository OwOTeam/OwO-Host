package inventory

import (
	"context"
	"testing"
)

type answers []string

func (a *answers) Read(context.Context) ([]Machine, string) {
	status := (*a)[0]
	*a = (*a)[1:]
	if status != "connected" {
		return nil, status
	}
	return []Machine{{ID: "1"}}, status
}

func TestOneUnansweredReadKeepsTheLastState(t *testing.T) {
	for _, c := range []struct {
		reads []string
		want  string
	}{
		{[]string{"offline"}, "offline"}, // nothing to keep yet
		{[]string{"connected", "offline"}, "connected"},
		{[]string{"connected", "offline", "offline"}, "offline"},
		{[]string{"connected", "offline", "connected", "offline"}, "connected"},
		{[]string{"connected", "unauthorized"}, "unauthorized"},
	} {
		script := answers(c.reads)
		m := New("vmware", &script)
		for range c.reads {
			m.Refresh(context.Background())
		}
		snap := m.Snapshot()
		if snap.Status != c.want {
			t.Errorf("after %v: %q, want %q", c.reads, snap.Status, c.want)
		}
		if c.reads[0] == "connected" && len(snap.Machines) != 1 {
			t.Errorf("after %v: the list is gone", c.reads)
		}
	}
}
