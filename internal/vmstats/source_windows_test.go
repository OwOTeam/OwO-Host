package vmstats

import (
	"errors"
	"os"
	"testing"
	"time"
)

// Set OWOVM_TEST_VMX to the configuration file of a running VM to try the real lookup.
func TestWindowsSourceFindsRunningVM(t *testing.T) {
	vmx := os.Getenv("OWOVM_TEST_VMX")
	if vmx == "" {
		t.Skip("OWOVM_TEST_VMX is not set")
	}
	source := NewSource()
	first, err := source.CPUTime(vmx)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	second, err := source.CPUTime(vmx)
	if err != nil || second.Instance != first.Instance || second.Seconds < first.Seconds {
		t.Fatalf("first %+v second %+v err %v", first, second, err)
	}
	t.Logf("vmx cpu seconds %.3f then %.3f (%s)", first.Seconds, second.Seconds, second.Instance)
}

func TestWindowsSourceStoppedVM(t *testing.T) {
	if _, err := NewSource().CPUTime(`C:\no\such\vm.vmx`); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("got %v", err)
	}
}
