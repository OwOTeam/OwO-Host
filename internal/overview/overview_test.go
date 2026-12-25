package overview

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestEachAccountKeepsItsOwnPage(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	layout := []Widget{{"figures", "full"}, {"wake", "narrow"}}
	if _, err := s.SetWidgets("alice", layout); err != nil {
		t.Fatal(err)
	}
	page, err := s.SetDevices("alice", []Device{{" NAS ", "AA-BB-CC-DD-EE-01"}})
	if err != nil || !reflect.DeepEqual(page.Widgets, layout) || !reflect.DeepEqual(page.Devices, []Device{{"NAS", "aa:bb:cc:dd:ee:01"}}) {
		t.Fatalf("%+v %v", page, err)
	}
	if got := s.Get("bob"); got.Widgets != nil || got.Devices != nil {
		t.Fatalf("bob sees %+v", got)
	}
	// An empty page and the default one are different things, also after a restart.
	s.SetWidgets("bob", []Widget{})
	again, err := Open(dir)
	if err != nil || !reflect.DeepEqual(again.Get("alice"), page) || again.Get("bob").Widgets == nil {
		t.Fatalf("%+v %+v %v", again.Get("alice"), again.Get("bob"), err)
	}
	if p, err := again.SetWidgets("alice", nil); err != nil || p.Widgets != nil || len(p.Devices) != 1 {
		t.Fatalf("the default layout keeps the devices: %+v %v", p, err)
	}
	if info, _ := os.Stat(filepath.Join(dir, "overview.json")); info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("others can read it: %v", info.Mode())
	}
}

func TestInvalidPagesAreRefused(t *testing.T) {
	s, _ := Open(t.TempDir())
	many := make([]Widget, maxWidgets+1)
	for i := range many {
		many[i] = Widget{"w" + strings.Repeat("x", i%30) + string(rune('a'+i%26)), "half"}
	}
	for _, list := range [][]Widget{{{"Figures", "full"}}, {{"figures", "huge"}}, {{"", "full"}}, {{"net", "half"}, {"net", "full"}}, {{"../x", "full"}}, many} {
		if _, err := s.SetWidgets("alice", list); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v: %v", list, err)
		}
	}
	const mac = "aa:bb:cc:dd:ee:01"
	for _, list := range [][]Device{{{"", mac}}, {{"NAS", "aa:bb"}}, {{"NAS", mac}, {"PC", strings.ToUpper(mac)}}, {{"a\nb", mac}}, {{strings.Repeat("字", maxName+1), mac}}, make([]Device, maxDevices+1)} {
		if _, err := s.SetDevices("alice", list); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v: %v", list, err)
		}
	}
	if p := s.Get("alice"); p.Widgets != nil || p.Devices != nil {
		t.Fatalf("something was kept: %+v", p)
	}
}

func TestASaveThatFailsChangesNothing(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	os.Mkdir(filepath.Join(dir, "overview.json.tmp"), 0o700)
	if _, err := s.SetWidgets("alice", []Widget{{"net", "half"}}); err == nil || s.Get("alice").Widgets != nil {
		t.Fatalf("%v %+v", err, s.Get("alice"))
	}
}
