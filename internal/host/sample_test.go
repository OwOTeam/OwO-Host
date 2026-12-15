package host

import (
	"testing"
	"time"
)

func TestRate(t *testing.T) {
	now := time.Now()
	b := baseline{now, 100, 12}
	if r := b.rate(baseline{now.Add(-2 * time.Second), 80, 4}); r == nil || r.Rx != 10 || r.Tx != 4 {
		t.Fatal(r)
	}
	for _, prev := range []baseline{{}, {now, 100, 12}, {now.Add(-time.Second), 101, 12}} {
		if b.rate(prev) != nil {
			t.Fatal("expected a fresh baseline")
		}
	}
}

func TestOSRelease(t *testing.T) {
	cases := map[string]string{
		"NAME=\"Debian GNU/Linux\"\nPRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nVERSION_ID=\"12\"\n": "Debian GNU/Linux 12 (bookworm)",
		"# comment\nNAME='Rocky Linux'\nVERSION='9.4 (Blue Onyx)'\n":                                     "Rocky Linux 9.4 (Blue Onyx)",
		"NAME=Alpine\n": "Alpine",
		"":              "",
	}
	for text, want := range cases {
		if got := osRelease(text); got != want {
			t.Errorf("osRelease(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestIdentifyNamesTheRelease(t *testing.T) {
	id := Identify(t.Context())
	if id.OS == "linux" && (id.System == "" || id.Kernel == "") {
		t.Fatalf("no release or kernel on Linux: %+v", id)
	}
}
