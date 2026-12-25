package vmrestaccount

import (
	"slices"
	"syscall"
	"testing"
	"time"
)

// A vmrest that does not end in time is killed; nothing to end is reported.
func TestRestartKillsAVMRestThatDoesNotEnd(t *testing.T) {
	list, send, grace := running, kill, restartGrace
	defer func() { running, kill, restartGrace = list, send, grace }()
	restartGrace = 50 * time.Millisecond
	for name, tc := range map[string]struct {
		pids []int
		ends bool // on SIGTERM
		ok   bool
		sent []syscall.Signal
	}{
		"none":  {nil, true, false, nil},
		"ends":  {[]int{7}, true, true, []syscall.Signal{syscall.SIGTERM}},
		"stays": {[]int{7}, false, true, []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL}},
	} {
		alive := tc.pids
		var sent []syscall.Signal
		running = func() []int { return slices.Clone(alive) }
		kill = func(_ int, s syscall.Signal) error {
			sent = append(sent, s)
			if tc.ends || s == syscall.SIGKILL {
				alive = nil
			}
			return nil
		}
		if ok := Restart(); ok != tc.ok || !slices.Equal(sent, tc.sent) {
			t.Errorf("%s: %v %v", name, ok, sent)
		}
	}
}
