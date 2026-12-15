package host

import (
	"os"
	"testing"
	"time"
)

func TestBusiestProcesses(t *testing.T) {
	before := map[int32]usage{1: {cpu: 10, created: 1}, 2: {cpu: 5, created: 1}, 3: {cpu: 100, created: 1}}
	now := map[int32]usage{1: {cpu: 14, created: 1, memory: 5}, 2: {cpu: 5, created: 1, memory: 900}, 3: {cpu: 1, created: 9, memory: 1}, 4: {cpu: 50, created: 9}}
	for pid := int32(100); pid < 300; pid++ {
		now[pid] = usage{created: 1, memory: 10 + uint64(pid)}
	}
	list := busiest(before, now, 2, 4)
	if len(list) < topProcesses || len(list) > 2*topProcesses {
		t.Fatalf("%d processes", len(list))
	}
	if list[0].PID != 1 || list[0].CPU != 50 { // 4 CPU seconds in 2 s on 4 cores
		t.Fatalf("%+v", list[0])
	}
	for _, p := range list[1:] {
		if p.CPU != 0 {
			t.Fatalf("a new process, or a reused number, has no reading yet: %+v", p)
		}
	}
	if list[1].PID != 2 {
		t.Fatalf("equal ones go by memory: %+v", list[1])
	}
}

func TestThisProcessIsFound(t *testing.T) {
	var s ProcessSampler
	end := time.Now().Add(1500 * time.Millisecond)
	go func() {
		for time.Now().Before(end) {
		}
	}()
	list, err := s.Top(t.Context())
	if err != nil || list.Total < 2 {
		t.Fatalf("%+v %v", list, err)
	}
	for _, p := range list.Processes {
		if p.PID == int32(os.Getpid()) {
			if p.CPU <= 0 || p.Memory == 0 || p.Name == "" {
				t.Fatalf("%+v", p)
			}
			return
		}
	}
	t.Fatal("a busy process should be in the list")
}
