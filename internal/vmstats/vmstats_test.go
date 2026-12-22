package vmstats

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fakeSource struct {
	reading Reading
	err     error
}

func (f *fakeSource) Read(string) (Reading, error) { return f.reading, f.err }

var start = time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

func running(vcpus int) func() []Machine {
	return func() []Machine {
		return []Machine{{ID: "vm", Path: "/vm.vmx", VCPUs: vcpus, Running: true}}
	}
}

func TestCPUIsSharedAcrossVCPUs(t *testing.T) {
	src := &fakeSource{reading: Reading{Seconds: 10, Instance: "a"}}
	s := New(src, running(2), Options{})
	s.Sample(t.Context(), start)
	src.reading.Seconds = 14 // 4 CPU seconds in 2 s on 2 vCPUs: fully busy
	s.Sample(t.Context(), start.Add(2*time.Second))
	src.reading.Seconds = 14.5
	s.Sample(t.Context(), start.Add(4*time.Second))
	got, ok := s.Series("vm")
	if !ok || !got.Available || len(got.Points) != 2 {
		t.Fatalf("series %+v ok %v", got, ok)
	}
	if math.Abs(got.Points[0].CPU-100) > 1e-9 || math.Abs(got.Points[1].CPU-12.5) > 1e-9 {
		t.Fatalf("points %+v", got.Points)
	}
}

func TestBaselineRestartsWhenProcessChanges(t *testing.T) {
	src := &fakeSource{reading: Reading{Seconds: 500, Instance: "old"}}
	s := New(src, running(1), Options{})
	s.Sample(t.Context(), start)
	src.reading = Reading{Seconds: 1, Instance: "new"} // VM was restarted
	s.Sample(t.Context(), start.Add(2*time.Second))
	if got, _ := s.Series("vm"); len(got.Points) != 0 {
		t.Fatalf("a restart must not produce a point: %+v", got.Points)
	}
	src.reading = Reading{Seconds: 2, Instance: "new"}
	s.Sample(t.Context(), start.Add(4*time.Second))
	if got, _ := s.Series("vm"); len(got.Points) != 1 || got.Points[0].CPU != 50 {
		t.Fatalf("points %+v", got.Points)
	}
}

func TestReadingsAboveTheCeilingAreClamped(t *testing.T) {
	src := &fakeSource{reading: Reading{Seconds: 0, Instance: "a"}}
	s := New(src, running(1), Options{})
	s.Sample(t.Context(), start)
	src.reading.Seconds = 9
	s.Sample(t.Context(), start.Add(2*time.Second))
	if got, _ := s.Series("vm"); got.Points[0].CPU != 100 {
		t.Fatalf("points %+v", got.Points)
	}
}

func TestOnlyFiveMinutesAreKept(t *testing.T) {
	src := &fakeSource{}
	s := New(src, running(1), Options{})
	for i := 0; i < 200; i++ {
		src.reading = Reading{Seconds: float64(i), Instance: "a"}
		s.Sample(t.Context(), start.Add(time.Duration(i)*2*time.Second))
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
	src := &fakeSource{reading: Reading{Seconds: 1, Instance: "a"}}
	s := New(src, running(1), Options{})
	s.Sample(t.Context(), start)
	src.reading.Seconds = 2
	s.Sample(t.Context(), start.Add(2*time.Second))
	for _, c := range []struct {
		err  error
		want string
	}{
		{ErrNotRunning, ReasonNotRunning},
		{ErrUnsupported, ReasonUnsupported},
		{errors.New("denied"), ReasonUnavailable},
	} {
		src.err = c.err
		s.Sample(t.Context(), start.Add(4*time.Second))
		got, _ := s.Series("vm")
		if got.Available || got.Reason != c.want || len(got.Points) != 0 {
			t.Fatalf("%v: %+v", c.err, got)
		}
	}
}

func TestStoppedAndUnknownMachines(t *testing.T) {
	machines := []Machine{{ID: "off", Path: "/off.vmx", VCPUs: 1}}
	s := New(&fakeSource{}, func() []Machine { return machines }, Options{})
	s.Sample(t.Context(), start)
	if got, ok := s.Series("off"); !ok || got.Available || got.Reason != ReasonNotRunning {
		t.Fatalf("%+v %v", got, ok)
	}
	if _, ok := s.Series("missing"); ok {
		t.Fatal("unknown VM must not be found")
	}
	machines[0].Running = true
	s.Sample(t.Context(), start)
	machines[0].Running = false
	s.Sample(t.Context(), start.Add(2*time.Second))
	if len(s.tracks) != 0 {
		t.Fatal("a stopped VM must lose its history")
	}
}

func TestUnknownVCPUCountIsUnavailable(t *testing.T) {
	s := New(&fakeSource{reading: Reading{Seconds: 1, Instance: "a"}}, running(0), Options{})
	s.Sample(t.Context(), start)
	if got, _ := s.Series("vm"); got.Available || got.Reason != ReasonUnavailable {
		t.Fatalf("%+v", got)
	}
}

func TestMemoryDiskAndNetworkRates(t *testing.T) {
	config := filepath.Join(t.TempDir(), "vm.vmx")
	os.WriteFile(config, []byte("ethernet0.present = \"TRUE\"\nethernet0.generatedAddress = \"00:0C:29:AA:BB:01\"\nethernet1.present = \"TRUE\"\nethernet1.addressType = \"static\"\nethernet1.address = \"00:50:56:00:00:02\"\n"), 0o600)
	src := &fakeSource{reading: Reading{Seconds: 1, Instance: "a", PID: 7, Memory: 100}}
	disks, reason := map[int]Bytes{7: {1000, 0}}, ""
	asked := 0
	adapters := map[string]Packets{"00:0c:29:aa:bb:01": {10, 5}, "00:50:56:00:00:02": {1, 1}, "00:0c:29:ff:ff:ff": {9999, 9999}}
	s := New(src, func() []Machine { return []Machine{{ID: "vm", Path: config, VCPUs: 1, MemoryMiB: 2048, Running: true}} }, Options{
		DiskIO:  func(context.Context) (map[int]Bytes, string) { asked++; return disks, reason },
		Packets: func() map[string]Packets { return adapters },
	})
	s.Sample(t.Context(), start)
	disks, adapters = map[int]Bytes{7: {5000, 2000}}, map[string]Packets{"00:0c:29:aa:bb:01": {30, 5}, "00:50:56:00:00:02": {1, 3}}
	src.reading.Memory = 300
	s.Sample(t.Context(), start.Add(2*time.Second))
	got, _ := s.Series("vm")
	p := got.Points[0]
	if p.Memory != 300 || *p.DiskRead != 2000 || *p.DiskWrite != 1000 || *p.Received != 10 || *p.Sent != 1 || got.MemoryLimit != 2<<30 || got.DiskReason+got.NetReason != "" {
		t.Fatalf("%+v %+v", got, p)
	}
	if now := s.Latest(); len(now) != 1 || now[0].Point.Memory != 300 || s.PIDs()[7] != "vm" {
		t.Fatalf("%+v", now)
	}
	// The helper went away and the adapter was replaced: no invented rates, and no flood of questions.
	disks, reason, adapters = nil, "agentOff", map[string]Packets{"00:0c:29:aa:bb:01": {1, 1}}
	for i := 2; i < 10; i++ {
		s.Sample(t.Context(), start.Add(time.Duration(i)*2*time.Second))
	}
	got, _ = s.Series("vm")
	if p := got.Points[1]; p.DiskRead != nil || p.Received != nil || got.DiskReason != "agentOff" || asked != 3 {
		t.Fatalf("%+v %+v asked %d", got, p, asked)
	}
}

func TestSpaceIsSplitByPurpose(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	write := func(path string, size int) {
		t.Helper()
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const block = 64 << 10 // whole blocks on any file system
	write(filepath.Join(root, "vm-flat.vmdk"), 4*block)
	write(filepath.Join(root, "vm-000001.vmdk"), 2*block)
	write(filepath.Join(root, "vm-Snapshot1.vmem"), block)
	write(filepath.Join(root, "vm.vmem"), 3*block)
	write(filepath.Join(root, "vmware.log"), block)
	write(filepath.Join(root, "clone", "clone.vmx"), 10)
	write(filepath.Join(root, "clone", "clone.vmdk"), 8*block)
	external := filepath.Join(other, "data.vmdk")
	os.WriteFile(external, append([]byte("RW 4096 FLAT \"x\" 0\n"), make([]byte, block)...), 0o600)
	config := filepath.Join(root, "vm.vmx")
	os.WriteFile(config, []byte("scsi0:0.present = \"TRUE\"\nscsi0:0.fileName = \""+external+"\"\n"), 0o600)
	s, err := MeasureSpace(config)
	if err != nil {
		t.Fatal(err)
	}
	near := func(got uint64, want int) bool { return got >= uint64(want) && got < uint64(want)+block }
	if !near(s.Disks, 5*block) || !near(s.Snapshots, 3*block) || !near(s.Memory, 3*block) || !near(s.Other, block) || s.Capacity != 4096*512 {
		t.Fatalf("%+v", s)
	}
	if s.Total != s.Disks+s.Snapshots+s.Memory+s.Other {
		t.Fatalf("%+v", s)
	}
}

func TestFoldersWithBracketsAreNotPatterns(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Win [11]")
	os.MkdirAll(dir, 0o755)
	for _, name := range []string{"a.vmdk", "b.VMX", "c.nvram"} {
		os.WriteFile(filepath.Join(dir, name), nil, 0o600)
	}
	if !holdsMachine(dir) {
		t.Fatal("the machine in it is not seen")
	}
	if got := filesWith(dir, ".nvram", ".vmdk"); len(got) != 2 || filepath.Base(got[0]) != "c.nvram" || filepath.Base(got[1]) != "a.vmdk" {
		t.Fatal(got)
	}
}
