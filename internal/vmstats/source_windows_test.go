package vmstats

import (
	"errors"
	"os"
	"testing"
	"time"
)

// Set OWOHOST_TEST_VMX to the configuration file of a running VM to try the real lookup.
func TestWindowsSourceFindsRunningVM(t *testing.T) {
	vmx := os.Getenv("OWOHOST_TEST_VMX")
	if vmx == "" {
		t.Skip("OWOHOST_TEST_VMX is not set")
	}
	source := NewSource()
	first, err := source.Read(vmx)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	second, err := source.Read(vmx)
	if err != nil || second.Instance != first.Instance || second.Seconds < first.Seconds {
		t.Fatalf("first %+v second %+v err %v", first, second, err)
	}
	if second.Memory == 0 || second.Disk == nil {
		t.Fatalf("memory and disk counters are missing: %+v", second)
	}
	t.Logf("vmx cpu seconds %.3f then %.3f (%s)", first.Seconds, second.Seconds, second.Instance)
}

func TestWindowsSourceStoppedVM(t *testing.T) {
	if _, err := NewSource().Read(`C:\no\such\vm.vmx`); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("got %v", err)
	}
}
