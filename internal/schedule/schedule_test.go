package schedule

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	_ "time/tzdata"
)

func TestTasksRunOnceInTheirMinute(t *testing.T) {
	var ran []string
	var mu sync.Mutex
	s, err := Open(t.TempDir(), func(_ context.Context, task Task) string {
		mu.Lock()
		defer mu.Unlock()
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
	s.runs.Wait()
	slices.Sort(ran)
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

// at runs one daily task through ticks at the given times and returns when it started.
func at(t *testing.T, clock string, ticks ...time.Time) string {
	t.Helper()
	var now time.Time
	s, _ := Open(t.TempDir(), func(context.Context, Task) string { return "" })
	s.Now = func() time.Time { return now }
	if _, err := s.Put(Task{Name: "x", Kind: "vm", VMID: "1", Action: "on", At: clock, Days: []int{0, 1, 2, 3, 4, 5, 6}, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	var started []string
	last := ""
	for _, now = range ticks {
		s.Tick(context.Background())
		s.runs.Wait()
		if at := s.List()[0].Started; at != nil && at.String() != last {
			last = at.String()
			started = append(started, at.Format("02 15:04 -0700"))
		}
	}
	return strings.Join(started, ", ")
}

func TestEveryMinuteSinceTheLastTickCounts(t *testing.T) {
	day := func(clock string) time.Time {
		at, err := time.ParseInLocation("2006-01-02 15:04:05", "2026-12-"+clock, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	for _, tc := range []struct {
		name, clock, want string
		ticks             []time.Time
	}{
		{"a late tick", "07:30", "18 07:30 +0000", []time.Time{day("18 07:29:50"), day("18 07:32:10"), day("18 07:32:30")}},
		{"across midnight", "23:59", "18 23:59 +0000", []time.Time{day("18 23:58:50"), day("19 00:01:10")}},
		{"midnight itself", "00:00", "19 00:00 +0000", []time.Time{day("18 23:58:50"), day("19 00:01:10")}},
		{"a long sleep", "07:30", "", []time.Time{day("18 07:29:50"), day("18 09:00:10"), day("18 09:00:30")}},
		{"the panel started later", "07:30", "", []time.Time{day("18 07:31:00")}},
		{"the clock went back", "07:30", "18 07:30 +0000, 19 07:30 +0000", []time.Time{day("18 07:30:10"), day("18 07:20:00"), day("18 07:30:10"), day("19 07:30:10")}},
	} {
		if got := at(t, tc.clock, tc.ticks...); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestClockChangesRunATaskOnce(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	var spring, autumn []time.Time
	for i := range 6 * 60 {
		spring = append(spring, time.Date(2026, 3, 28, 23, 0, 7, 0, time.UTC).Add(time.Duration(i)*time.Minute).In(berlin))
		autumn = append(autumn, time.Date(2026, 10, 24, 22, 0, 7, 0, time.UTC).Add(time.Duration(i)*time.Minute).In(berlin))
	}
	for clock, want := range map[string][2]string{
		"02:30": {"29 03:00 +0200", "25 02:30 +0200"},
		"03:00": {"29 03:00 +0200", "25 03:00 +0100"},
		"01:59": {"29 01:59 +0100", "25 01:59 +0200"},
	} {
		if got := at(t, clock, spring...); got != want[0] {
			t.Errorf("%s in spring: %q, want %q", clock, got, want[0])
		}
		if got := at(t, clock, autumn...); got != want[1] {
			t.Errorf("%s in autumn: %q, want %q", clock, got, want[1])
		}
	}
}

func TestASlowTaskHoldsUpOnlyItsOwnMachine(t *testing.T) {
	gate, began := make(chan struct{}), make(chan string, 8)
	s, _ := Open(t.TempDir(), func(_ context.Context, task Task) string {
		began <- task.Name
		if task.Name == "slow" {
			<-gate
		}
		return ""
	})
	now := time.Date(2026, 12, 18, 7, 30, 5, 0, time.UTC)
	s.Now = func() time.Time { return now }
	add := func(name, vm, at string) {
		if _, err := s.Put(Task{Name: name, Kind: "vm", VMID: vm, Action: "on", At: at, Days: []int{5}, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	add("slow", "1", "07:30")
	add("after", "1", "07:31")
	add("other", "2", "07:31")
	s.Tick(context.Background())
	if name := <-began; name != "slow" {
		t.Fatal(name)
	}
	now = now.Add(time.Minute)
	s.Tick(context.Background())
	if name := <-began; name != "other" {
		t.Fatal(name)
	}
	if first := s.List()[0]; first.LastRun != nil || first.Started == nil {
		t.Fatalf("no result before it ends: %+v", first)
	}
	close(gate)
	s.runs.Wait()
	if name := <-began; name != "after" || len(began) != 0 {
		t.Fatal(name)
	}
}

// A list that cannot be saved is refused and not shown either.
func TestASaveThatFailsChangesNothing(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, nil)
	task := Task{Name: "x", Kind: "vm", VMID: "1", Action: "on", At: "07:30", Days: []int{1}, Enabled: true}
	kept, err := s.Put(task)
	if err != nil {
		t.Fatal(err)
	}
	os.Mkdir(filepath.Join(dir, "schedules.json.tmp"), 0o700)
	if _, err := s.Put(task); err == nil {
		t.Fatal("saved")
	}
	if _, err := s.Delete(kept.ID); err == nil {
		t.Fatal("deleted")
	}
	if got := s.List(); len(got) != 1 || got[0].ID != kept.ID {
		t.Fatalf("%+v", got)
	}
}

func TestNextStart(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	// Friday 18 December 2026.
	now := time.Date(2026, 12, 18, 7, 30, 5, 0, zone)
	for _, c := range []struct {
		at   string
		days []int
		want string
	}{
		{"08:00", []int{5}, "2026-12-18T08:00:00+01:00"},
		{"07:30", []int{5}, "2026-12-25T07:30:00+01:00"}, // this minute has begun: a week later
		{"07:00", []int{1, 5}, "2026-12-21T07:00:00+01:00"},
		{"07:00", []int{0, 1, 2, 3, 4, 5, 6}, "2026-12-19T07:00:00+01:00"},
	} {
		next := Task{At: c.at, Days: c.days, Enabled: true}.Next(now)
		if next == nil || next.Format(time.RFC3339) != c.want {
			t.Errorf("%s %v: %v, want %s", c.at, c.days, next, c.want)
		}
	}
	if next := (Task{At: "08:00", Days: []int{5}}).Next(now); next != nil {
		t.Errorf("paused: %v", next)
	}
}
