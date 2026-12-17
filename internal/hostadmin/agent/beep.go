package agent

import (
	"encoding/binary"
	"errors"
	"net/http"
	"os"
	"time"

	"owohost/internal/hostadmin"
)

// Note is one tone of a beep pattern; Hz 0 is a rest.
type Note struct {
	Hz int `json:"hz"`
	Ms int `json:"ms"`
}

const (
	maxNotes   = 32
	maxPattern = 10 * time.Second
	evSnd      = 0x12 // EV_SND
	sndTone    = 0x02 // SND_TONE
)

// pause waits between tones; tests make it instant.
var pause = time.Sleep

func validPattern(notes []Note) bool {
	if len(notes) == 0 || len(notes) > maxNotes {
		return false
	}
	var total time.Duration
	for _, n := range notes {
		if n.Ms < 20 || n.Ms > 3000 || n.Hz != 0 && (n.Hz < 100 || n.Hz > 5000) {
			return false
		}
		total += time.Duration(n.Ms) * time.Millisecond
	}
	return total <= maxPattern
}

// beep plays a pattern on the PC speaker through the kernel's pcspkr input device. Whether anything
// is heard depends on a buzzer on the board.
func (a *Agent) beep(r *http.Request) (any, error) {
	var body struct{ Notes []Note }
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if !validPattern(body.Notes) {
		return nil, hostadmin.Fail(http.StatusBadRequest, "invalid")
	}
	f, err := os.OpenFile(a.Paths.Speaker, os.O_WRONLY, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, hostadmin.Fail(http.StatusConflict, "noSpeaker")
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	defer tone(f, 0) // never leave it sounding
	for _, n := range body.Notes {
		if err := tone(f, n.Hz); err != nil {
			return nil, err
		}
		pause(time.Duration(n.Ms) * time.Millisecond)
	}
	return map[string]string{"result": "ok"}, nil
}

// tone writes one struct input_event as laid out on 64-bit Linux: a zero timestamp (two 64-bit
// fields), type, code and value.
func tone(f *os.File, hz int) error {
	event := make([]byte, 24)
	binary.LittleEndian.PutUint16(event[16:], evSnd)
	binary.LittleEndian.PutUint16(event[18:], sndTone)
	binary.LittleEndian.PutUint32(event[20:], uint32(hz))
	_, err := f.Write(event)
	return err
}

func (a *Agent) speaker(*http.Request) (any, error) {
	_, err := os.Stat(a.Paths.Speaker)
	return map[string]bool{"present": err == nil}, nil
}
