package vmstats

import (
	"errors"
	"math"
	"testing"
	"time"
)

type fakeSource struct {
	reading Reading
	err     error
}

func (f *fakeSource) CPUTime(string) (Reading, error) { return f.reading, f.err }

var start = time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

func running(vcpus int) func() []Machine {
	return func() []Machine {
		return []Machine{{ID: "vm", Path: "/vm.vmx", VCPUs: vcpus, Running: true}}
	}
}

func TestCPUIsSharedAcrossVCPUs(t *testing.T) {
	src := &fakeSource{reading: Reading{10, "a"}}
	s := New(src, running(2))
	s.Sample(start)
	src.reading.Seconds = 14 // 4 CPU seconds in 2 s on 2 vCPUs: fully busy
	s.Sample(start.Add(2 * time.Second))
	src.reading.Seconds = 14.5
	s.Sample(start.Add(4 * time.Second))
	got, ok := s.Series("vm")
	if !ok || !got.Available || len(got.Points) != 2 {
		t.Fatalf("series %+v ok %v", got, ok)
	}
	if math.Abs(got.Points[0].CPU-100) > 1e-9 || math.Abs(got.Points[1].CPU-12.5) > 1e-9 {
		t.Fatalf("points %+v", got.Points)
	}
}

func TestBaselineRestartsWhenProcessChanges(t *testing.T) {
	src := &fakeSource{reading: Reading{500, "old"}}
	s := New(src, running(1))
	s.Sample(start)
	src.reading = Reading{1, "new"} // VM was restarted
	s.Sample(start.Add(2 * time.Second))
	if got, _ := s.Series("vm"); len(got.Points) != 0 {
		t.Fatalf("a restart must not produce a point: %+v", got.Points)
	}
	src.reading = Reading{2, "new"}
	s.Sample(start.Add(4 * time.Second))
	if got, _ := s.Series("vm"); len(got.Points) != 1 || got.Points[0].CPU != 50 {
		t.Fatalf("points %+v", got.Points)
	}
}

func TestReadingsAboveTheCeilingAreClamped(t *testing.T) {
	src := &fakeSource{reading: Reading{0, "a"}}
	s := New(src, running(1))
	s.Sample(start)
	src.reading.Seconds = 9
	s.Sample(start.Add(2 * time.Second))
	if got, _ := s.Series("vm"); got.Points[0].CPU != 100 {
		t.Fatalf("points %+v", got.Points)
	}
}

func TestOnlyFiveMinutesAreKept(t *testing.T) {
	src := &fakeSource{}
	s := New(src, running(1))
	for i := 0; i < 200; i++ {
		src.reading = Reading{float64(i), "a"}
		s.Sample(start.Add(time.Duration(i) * 2 * time.Second))
	}
	got, _ := s.Series("vm")
	if len(got.Points) != 150 {
		t.Fatalf("kept %d points", len(got.Points))
	}
	if span := got.Points[len(got.Points)-1].At.Sub(got.Points[0].At); span > window {
		t.Fatalf("span %v", span)
	}
}

func TestReasonsAndHistoryReset(t *testing.T) {
	src := &fakeSource{reading: Reading{1, "a"}}
	s := New(src, running(1))
	s.Sample(start)
	src.reading.Seconds = 2
	s.Sample(start.Add(2 * time.Second))
	for _, c := range []struct {
		err  error
		want string
	}{
		{ErrNotRunning, ReasonNotRunning},
		{ErrUnsupported, ReasonUnsupported},
		{errors.New("denied"), ReasonUnavailable},
	} {
		src.err = c.err
		s.Sample(start.Add(4 * time.Second))
		got, _ := s.Series("vm")
		if got.Available || got.Reason != c.want || len(got.Points) != 0 {
			t.Fatalf("%v: %+v", c.err, got)
		}
	}
}

func TestStoppedAndUnknownMachines(t *testing.T) {
	machines := []Machine{{ID: "off", Path: "/off.vmx", VCPUs: 1}}
	s := New(&fakeSource{}, func() []Machine { return machines })
	s.Sample(start)
	if got, ok := s.Series("off"); !ok || got.Available || got.Reason != ReasonNotRunning {
		t.Fatalf("%+v %v", got, ok)
	}
	if _, ok := s.Series("missing"); ok {
		t.Fatal("unknown VM must not be found")
	}
	machines[0].Running = true
	s.Sample(start)
	machines[0].Running = false
	s.Sample(start.Add(2 * time.Second))
	if len(s.tracks) != 0 {
		t.Fatal("a stopped VM must lose its history")
	}
}

func TestUnknownVCPUCountIsUnavailable(t *testing.T) {
	s := New(&fakeSource{reading: Reading{1, "a"}}, running(0))
	s.Sample(start)
	if got, _ := s.Series("vm"); got.Available || got.Reason != ReasonUnavailable {
		t.Fatalf("%+v", got)
	}
}
