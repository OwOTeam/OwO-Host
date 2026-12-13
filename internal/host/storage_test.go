package host

import (
	"testing"
	"time"
)

func TestDiskRates(t *testing.T) {
	v := Volume{Path: `C:\`, Device: "C:"}
	if counterName(v) != "C:" {
		v = Volume{Path: "/", Device: "/dev/sda1"}
	}
	name := counterName(v)
	var d DiskSampler
	start := time.Now()
	sample := func(read, write uint64, at time.Time) *DiskRate {
		s := Storage{Volumes: []Volume{v}}
		d.apply(&s, map[string]diskCount{name: {read, write}}, at)
		return s.Volumes[0].IO
	}
	if sample(1000, 2000, start) != nil {
		t.Fatal("the first sample has no rate")
	}
	got := sample(6000, 12000, start.Add(5*time.Second))
	if got == nil || got.Read != 1000 || got.Write != 2000 {
		t.Fatalf("%+v", got)
	}
	if sample(10, 20, start.Add(10*time.Second)) != nil {
		t.Fatal("a counter that went down gives no rate")
	}
}
