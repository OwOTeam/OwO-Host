package rgb

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"owohost/internal/openrgb"
)

func fakeServer(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go openrgb.NewFake().Serve(l)
	return l.Addr().String()
}

func TestListReadsDevices(t *testing.T) {
	m, _ := Open(fakeServer(t), t.TempDir())
	devices, code := m.List(context.Background())
	if code != "" || len(devices) != 3 {
		t.Fatalf("got %d devices, code %q", len(devices), code)
	}
	ram := devices[0]
	if ram.Type != "dram" || !ram.Tested || ram.Mode != "Rainbow Wave" || len(ram.Colors) != 10 || ram.Zones[0].LEDs != 10 {
		t.Fatalf("ram: %+v", ram)
	}
	if devices[2].Type != "cooler" || devices[2].Tested {
		t.Fatalf("cooler: %+v", devices[2])
	}
}

func TestApplyAndRemember(t *testing.T) {
	address, dir := fakeServer(t), t.TempDir()
	m, _ := Open(address, dir)
	ctx := context.Background()
	if name, code := m.Apply(ctx, 0, Setting{Action: "color", Color: "#00FF80"}); code != "" || name != "Corsair Vengeance RGB Pro DDR4" {
		t.Fatalf("color: %q %q", name, code)
	}
	if _, code := m.Apply(ctx, 1, Setting{Action: "off"}); code != "" {
		t.Fatal(code)
	}
	if _, code := m.Apply(ctx, 2, Setting{Action: "off"}); code != "" {
		t.Fatal(code)
	}
	devices, _ := m.List(ctx)
	if devices[0].Mode != "Static" || devices[0].Colors[3] != "#00ff80" || devices[0].Saved.Color != "#00FF80" {
		t.Fatalf("ram 0: %+v", devices[0])
	}
	if devices[1].Colors[0] != "#000000" || devices[2].Mode != "Off" {
		t.Fatalf("off: %+v %+v", devices[1], devices[2])
	}
	if _, err := os.Stat(filepath.Join(dir, "rgb.json")); err != nil {
		t.Fatal(err)
	}
	again, err := Open(address, dir)
	if err != nil || len(again.saved) != 3 {
		t.Fatalf("reopen: %v %v", err, again.saved)
	}
}

func TestApplyRejects(t *testing.T) {
	m, _ := Open(fakeServer(t), t.TempDir())
	ctx := context.Background()
	for _, c := range []struct {
		id   int
		s    Setting
		code string
	}{
		{0, Setting{Action: "color", Color: "red"}, CodeInvalid},
		{0, Setting{Action: "blink"}, CodeInvalid},
		{0, Setting{Action: "mode", Mode: "Disco"}, CodeInvalid},
		{9, Setting{Action: "off"}, CodeNotFound},
	} {
		if _, code := m.Apply(ctx, c.id, c.s); code != c.code {
			t.Errorf("%+v: got %q, want %q", c, code, c.code)
		}
	}
	idle, _ := Open("127.0.0.1:1", t.TempDir())
	if _, code := idle.List(ctx); code != CodeUnavailable {
		t.Fatalf("no server: %q", code)
	}
}

func TestRestoreAppliesSavedSettings(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "rgb.json"), []byte(`{"Corsair Vengeance RGB Pro DDR4|I2C: /dev/i2c-0, address 0x5A":{"action":"off"}}`), 0o600)
	m, err := Open(fakeServer(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	m.Restore(context.Background(), time.Millisecond, 3)
	devices, _ := m.List(context.Background())
	if devices[1].Colors[0] != "#000000" || devices[0].Colors[0] == "#000000" {
		t.Fatalf("restore: %v / %v", devices[1].Colors[0], devices[0].Colors[0])
	}
}
