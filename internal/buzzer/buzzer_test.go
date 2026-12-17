package buzzer

import (
	"context"
	"path/filepath"
	"testing"

	"owohost/internal/alert"
)

func TestBeepsOncePerNewAlert(t *testing.T) {
	var played [][]Note
	m, err := Open(t.TempDir(), func(_ context.Context, n []Note) error { played = append(played, n); return nil })
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	disk := alert.Alert{Key: "disk:/", Severity: alert.Warning}
	vm := alert.Alert{Key: "vm:1", Severity: alert.Critical}
	m.Alerts(ctx, []alert.Alert{vm})
	if len(played) != 0 {
		t.Fatal("off by default")
	}
	if err := m.Set(Settings{Enabled: true, Level: "critical", Pattern: "long"}); err != nil {
		t.Fatal(err)
	}
	m.Alerts(ctx, []alert.Alert{vm})   // already announced while off: still counts as seen
	m.Alerts(ctx, []alert.Alert{disk}) // a warning is below the level
	m.Alerts(ctx, []alert.Alert{disk, vm})
	m.Alerts(ctx, []alert.Alert{disk, vm})
	if len(played) != 1 || played[0][0].Ms != 1500 {
		t.Fatalf("played %v", played)
	}
	m.Set(Settings{Enabled: true, Level: "warning", Pattern: "custom", Notes: []Note{{440, 100}}})
	m.Alerts(ctx, nil)
	m.Alerts(ctx, []alert.Alert{disk})
	if len(played) != 2 || played[1][0].Hz != 440 {
		t.Fatalf("played %v", played)
	}
	for _, s := range []Settings{{Level: "info", Pattern: "long"}, {Level: "critical", Pattern: "tune"}, {Level: "critical", Pattern: "custom"}} {
		if m.Set(s) != ErrInvalid {
			t.Errorf("%+v accepted", s)
		}
	}
	again, _ := Open(filepath.Dir(m.file), nil)
	if again.Get().Pattern != "custom" || again.Get().Notes[0].Hz != 440 {
		t.Fatalf("reopen: %+v", again.Get())
	}
}
