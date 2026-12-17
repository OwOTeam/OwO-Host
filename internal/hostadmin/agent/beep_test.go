package agent

import (
	"encoding/binary"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"owohost/internal/hostadmin"
)

func TestBeepWritesTonesAndEndsSilent(t *testing.T) {
	a, _, _ := newAgent(t)
	a.Paths.Speaker = filepath.Join(t.TempDir(), "spkr")
	pause = func(time.Duration) {}
	defer func() { pause = time.Sleep }()
	play := func(body string) error {
		_, err := a.beep(httptest.NewRequest("POST", "/v1/buzzer", strings.NewReader(body)))
		return err
	}
	if hostadmin.AsError(play(`{"notes":[{"hz":880,"ms":200}]}`)).Code != "noSpeaker" {
		t.Fatal("no device")
	}
	os.WriteFile(a.Paths.Speaker, nil, 0o600)
	if err := play(`{"notes":[{"hz":880,"ms":200},{"hz":0,"ms":100},{"hz":440,"ms":200}]}`); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(a.Paths.Speaker)
	var tones []uint32
	for i := 0; i+24 <= len(data); i += 24 {
		if binary.LittleEndian.Uint16(data[i+16:]) != evSnd || binary.LittleEndian.Uint16(data[i+18:]) != sndTone {
			t.Fatalf("event %d", i/24)
		}
		tones = append(tones, binary.LittleEndian.Uint32(data[i+20:]))
	}
	if len(tones) != 4 || tones[0] != 880 || tones[1] != 0 || tones[2] != 440 || tones[3] != 0 {
		t.Fatalf("tones %v", tones)
	}
	for _, body := range []string{`{"notes":[]}`, `{"notes":[{"hz":50,"ms":200}]}`, `{"notes":[{"hz":880,"ms":5}]}`,
		`{"notes":[{"hz":880,"ms":3000},{"hz":880,"ms":3000},{"hz":880,"ms":3000},{"hz":880,"ms":3000}]}`, `{"notes":[],"cmd":"x"}`} {
		if hostadmin.AsError(play(body)).Code != "invalid" {
			t.Errorf("%s accepted", body)
		}
	}
}
