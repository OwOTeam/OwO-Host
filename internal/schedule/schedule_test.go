package schedule

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestTasksRunOnceInTheirMinute(t *testing.T) {
	var ran []string
	s, err := Open(t.TempDir(), func(_ context.Context, task Task) string {
		ran = append(ran, task.Name)
		if task.Kind == "wol" {
			return "wakeFailed"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	// Friday 18 December 2026, 07:30 local time.
	now := time.Date(2026, 12, 18, 7, 30, 5, 0, time.Local)
	s.Now = func() time.Time { return now }
	vm, err := s.Put(Task{Name: "start build", Kind: "vm", VMID: "1", VMName: "build", Action: "on", At: "07:30", Days: []int{5, 1, 5}, Enabled: true})
	if err != nil || vm.ID == "" || len(vm.Days) != 2 {
		t.Fatalf("%+v %v", vm, err)
	}
	s.Put(Task{Name: "wake nas", Kind: "wol", MAC: "AA-BB-CC-DD-EE-FF", At: "07:30", Days: []int{5}, Enabled: true})
	s.Put(Task{Name: "weekend", Kind: "vm", VMID: "1", Action: "shutdown", At: "07:30", Days: []int{0, 6}, Enabled: true})
	s.Put(Task{Name: "paused", Kind: "vm", VMID: "1", Action: "shutdown", At: "07:30", Days: []int{5}})

	s.Tick(context.Background())
	now = now.Add(20 * time.Second)
	s.Tick(context.Background()) // same minute: not again
	if len(ran) != 2 || ran[0] != "start build" || ran[1] != "wake nas" {
		t.Fatalf("ran %v", ran)
	}
	list := s.List()
	if list[0].LastResult != "ok" || list[1].LastResult != "wakeFailed" || list[1].MAC != "aa:bb:cc:dd:ee:ff" || list[2].LastRun != nil {
		t.Fatalf("%+v", list)
	}
	again, _ := Open(s.file[:len(s.file)-len("schedules.json")], nil)
	if len(again.List()) != 4 || again.List()[0].LastRun == nil {
		t.Fatalf("reopen: %+v", again.List())
	}
	// Changing a task keeps its history; deleting removes it.
	vm.At = "08:00"
	if changed, err := s.Put(vm); err != nil || changed.LastResult != "ok" {
		t.Fatalf("%+v %v", changed, err)
	}
	if _, err := s.Delete(vm.ID); err != nil || len(s.List()) != 3 {
		t.Fatal(err)
	}
	if _, err := s.Delete("nope"); err != ErrNotFound {
		t.Fatal(err)
	}
}

func TestInvalidTasks(t *testing.T) {
	s, _ := Open(t.TempDir(), nil)
	for _, task := range []Task{
		{Name: "", Kind: "vm", VMID: "1", Action: "on", At: "07:30", Days: []int{1}},
		{Name: "x", Kind: "vm", VMID: "1", Action: "explode", At: "07:30", Days: []int{1}},
		{Name: "x", Kind: "vm", VMID: "1", Action: "on", At: "24:00", Days: []int{1}},
		{Name: "x", Kind: "vm", VMID: "1", Action: "on", At: "07:30", Days: []int{7}},
		{Name: "x", Kind: "vm", VMID: "1", Action: "on", At: "07:30"},
		{Name: "x", Kind: "wol", MAC: "nas", At: "07:30", Days: []int{1}},
		{Name: "x", Kind: "shell", At: "07:30", Days: []int{1}},
	} {
		if _, err := s.Put(task); err != ErrInvalid {
			t.Errorf("%+v: %v", task, err)
		}
	}
}

func TestMagicPacket(t *testing.T) {
	mac, _ := ParseMAC("01:02:03:04:05:06")
	p := MagicPacket(mac)
	if len(p) != 102 || !bytes.Equal(p[:6], bytes.Repeat([]byte{0xFF}, 6)) || !bytes.Equal(p[96:], mac) {
		t.Fatalf("% x", p)
	}
	if _, err := ParseMAC("01:02:03:04:05:06:07:08"); err == nil {
		t.Fatal("EUI-64 accepted")
	}
}
