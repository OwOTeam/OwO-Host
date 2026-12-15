package services

import (
	"slices"
	"testing"
)

func TestNamesAreCheckedAndCompleted(t *testing.T) {
	for in, want := range map[string]string{
		"nginx": "nginx.service", " ssh.service ": "ssh.service", "wg-quick@home": "wg-quick@home.service",
		"owohost": "", "OwOHost-guests.service": "", "-x": "", "a b": "", "a;b": "", "../x": "", "": "",
	} {
		if got, err := Name(in, "linux"); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for in, want := range map[string]string{"Spooler": "Spooler", "MSSQL$SQL EXPRESS": "MSSQL$SQL EXPRESS", "OwOHostAdmin": "", `a"b`: ""} {
		if got, _ := Name(in, "windows"); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestSystemdList(t *testing.T) {
	units := `[{"unit":"nginx.service","load":"loaded","active":"active","sub":"running","description":"Web"},
{"unit":"crs.service","load":"loaded","active":"activating","sub":"auto-restart","description":"CRS"},
{"unit":"setup.service","load":"loaded","active":"active","sub":"exited","description":"Once"},
{"unit":"bad.service","load":"loaded","active":"failed","sub":"failed","description":"Bad"},
{"unit":"ghost.service","load":"not-found","active":"inactive","sub":"dead","description":"ghost"},
{"unit":"off.service","load":"loaded","active":"inactive","sub":"dead","description":"Off"}]`
	files := `[{"unit_file":"nginx.service","state":"enabled"},{"unit_file":"off.service","state":"masked"},{"unit_file":"setup.service","state":"static"}]`
	list, err := FromSystemd(units, files)
	if err != nil || len(list) != 5 {
		t.Fatalf("%+v %v", list, err)
	}
	var got []string
	for _, s := range list {
		got = append(got, s.State+"/"+s.Start)
	}
	if want := []string{"running/auto", "changing/", "done/", "failed/", "stopped/disabled"}; !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestAllowedListRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if names, err := Allowed(dir); err != nil || len(names) != 0 {
		t.Fatal(names, err)
	}
	if err := SetAllowed(dir, []string{"b.service", "a.service", "b.service"}); err != nil {
		t.Fatal(err)
	}
	if names, _ := Allowed(dir); !slices.Equal(names, []string{"a.service", "b.service"}) {
		t.Fatal(names)
	}
}
