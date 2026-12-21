package ctl

import (
	"net"
	"owohost/internal/netcfg"
	"reflect"
	"strings"
	"testing"
)

func TestDefaultConfigListensAutomaticallyAndIsValid(t *testing.T) {
	c := DefaultConfig()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	// auto is this host's LAN address, over HTTPS; a machine without one stays on the loopback.
	want := "https://" + net.JoinHostPort(netcfg.Default(), "8780")
	if c.Loopback() {
		want = "http://127.0.0.1:8780"
	}
	if c.URL() != want {
		t.Fatalf("%s, want %s", c.URL(), want)
	}
	if len(c.Args("/data", false)) != 0 {
		t.Fatalf("defaults need no extra arguments: %v", c.Args("/data", false))
	}
}

func TestSeveralListenAddresses(t *testing.T) {
	c := DefaultConfig()
	c.Listen = "192.168.1.10, fd00::7"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.URL() != "https://192.168.1.10:8780" || c.Loopback() {
		t.Fatalf("the first address makes the URL: %s", c.URL())
	}
	c.Listen = "127.0.0.1,::1"
	if !c.Loopback() || c.URL() != "http://127.0.0.1:8780" {
		t.Fatal(c.URL())
	}
	for _, bad := range []string{"192.168.1.10,::", "0.0.0.0", "203.0.113.7", "192.168.1.10,2001:db8::7"} {
		c.Listen = bad
		if c.Validate() == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestValidateRefusesWhatThePanelWouldRefuse(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"unknown source":          func(c *Config) { c.Source = "vmwre" },
		"vmware without address":  func(c *Config) { c.Source = "vmware" },
		"endpoint without source": func(c *Config) { c.Endpoint = "http://x" },
		"all interfaces":          func(c *Config) { c.Listen = "0.0.0.0" },
		"not an address":          func(c *Config) { c.Listen = "vmhost.lan" },
		"port zero":               func(c *Config) { c.Port = 0 },
		"quote in a name":         func(c *Config) { c.Protect = []string{`bad"name`} },
		"empty host":              func(c *Config) { c.Hosts = []string{""} },
		"half an account": func(c *Config) {
			c.Source, c.Endpoint, c.VMRestUser = "vmware", "http://127.0.0.1:8697", "me"
		},
	} {
		c := DefaultConfig()
		mutate(&c)
		if c.Validate() == nil {
			t.Errorf("%s must be refused", name)
		}
	}
	c := DefaultConfig()
	c.Listen = "192.168.1.10"
	if c.Validate() != nil || c.URL() != "https://192.168.1.10:8780" || c.Loopback() {
		t.Errorf("a LAN address means HTTPS: %s", c.URL())
	}
	c.Listen = "::1"
	if c.URL() != "http://[::1]:8780" {
		t.Errorf("IPv6 needs brackets: %s", c.URL())
	}
}

func TestArgsAndApplyArgsRoundTrip(t *testing.T) {
	c := DefaultConfig()
	c.Source, c.Endpoint, c.Listen, c.Port = "vmware", "http://127.0.0.1:8697", "192.168.1.10", 9000
	c.Protect = []string{"Production VM", "db"}
	c.Hosts = []string{"vmhost.lan"}
	c.UpdateCheck = false
	c.VMRun = `C:\vm\vmrun.exe`
	c.VMDir, c.ImagesDir = "/srv/vms", "/srv/isos"
	c.Extra = []string{"-unknown", "x"}
	args := c.Args("/data", true)
	want := []string{"-source", "vmware", "-data", "/data", "-listen", "192.168.1.10", "-endpoint", "http://127.0.0.1:8697",
		"-port", "9000", "-protect", "Production VM", "-protect", "db", "-host", "vmhost.lan", "-update-check=false", "-vmrun", `C:\vm\vmrun.exe`, "-vm-dir", "/srv/vms", "-images", "/srv/isos", "-unknown", "x"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("\n got %q\nwant %q", args, want)
	}
	var back Config
	back.ApplyArgs(c.Args("/data", false))
	if back.Port != 9000 || !reflect.DeepEqual(back.Protect, c.Protect) || !reflect.DeepEqual(back.Hosts, c.Hosts) ||
		back.UpdateCheck || back.VMRun != c.VMRun || back.VMDir != c.VMDir || back.ImagesDir != c.ImagesDir || !reflect.DeepEqual(back.Extra, c.Extra) {
		t.Fatalf("%+v", back)
	}
}

func TestSplitAndJoinArgs(t *testing.T) {
	words, err := SplitArgs(`-protect "Production VM" -host vmhost.lan -x 'a b' ""`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-protect", "Production VM", "-host", "vmhost.lan", "-x", "a b", ""}
	if !reflect.DeepEqual(words, want) {
		t.Fatalf("%q", words)
	}
	if again, _ := SplitArgs(JoinArgs(words)); !reflect.DeepEqual(again, want) {
		t.Fatalf("round trip: %q", again)
	}
	if _, err := SplitArgs(`-protect "open`); err == nil {
		t.Fatal("an unclosed quote must be reported")
	}
	if w, _ := SplitArgs("   "); len(w) != 0 {
		t.Fatalf("%q", w)
	}
}

func TestEnvFileKeepsEverythingItDoesNotEdit(t *testing.T) {
	text := "# vmrest account\nOWOHOST_VMREST_USER=\nOWOHOST_VMREST_PASSWORD=\"secret\"\n# note\nOWOHOST_ARGS=-protect \"A B\"\nOTHER=1\n"
	e := ParseEnv(text)
	if e.Get("OWOHOST_VMREST_PASSWORD") != "secret" || e.Get("OWOHOST_ARGS") != `-protect "A B"` || e.Get("MISSING") != "" {
		t.Fatalf("%q %q", e.Get("OWOHOST_VMREST_PASSWORD"), e.Get("OWOHOST_ARGS"))
	}
	e.Set("OWOHOST_LISTEN", "192.168.1.10")
	e.Set("OWOHOST_VMREST_USER", "me")
	got := e.String()
	for _, keep := range []string{"# vmrest account", "# note", "OTHER=1", `OWOHOST_VMREST_PASSWORD="secret"`, "OWOHOST_VMREST_USER=me", "OWOHOST_LISTEN=192.168.1.10"} {
		if !strings.Contains(got, keep) {
			t.Errorf("lost %q in\n%s", keep, got)
		}
	}
	if strings.Count(got, "OWOHOST_VMREST_USER") != 1 {
		t.Errorf("a key must be edited in place:\n%s", got)
	}
	if ParseEnv("# OWOHOST_ARGS=commented\n").Get("OWOHOST_ARGS") != "" {
		t.Error("a commented line is not a setting")
	}
}

func TestAlertWebhooksAreValidated(t *testing.T) {
	c := DefaultConfig()
	c.AlertWebhooks = []string{"wecom=https://qyapi.example/send?key=k", "https://hooks.example/x"}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"telegram=https://x", "wecom=not-a-url", ""} {
		c.AlertWebhooks = []string{bad}
		err := c.Validate()
		if err == nil {
			t.Errorf("%q must be refused", bad)
		} else if strings.Contains(err.Error(), "not-a-url") && false {
			t.Error("unreachable")
		}
	}
	// The addresses never appear among the arguments the panel is started with.
	c.AlertWebhooks = []string{"wecom=https://qyapi.example/send?key=SECRET"}
	if strings.Contains(strings.Join(c.Args("/d", true), " "), "SECRET") {
		t.Fatal("a command line is visible to every local user")
	}
}
