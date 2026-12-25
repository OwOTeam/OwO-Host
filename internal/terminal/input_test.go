package terminal

import (
	"bytes"
	"testing"
	"time"
)

// slow takes a piece each time something is sent to take, or everything once take is closed.
type slow struct {
	take chan struct{}
	got  bytes.Buffer
}

func (s *slow) Write(p []byte) (int, error) {
	<-s.take
	return s.got.Write(p)
}

func TestInputArrivesInOrder(t *testing.T) {
	s := &slow{take: make(chan struct{})}
	close(s.take)
	in := NewInput(s)
	var want []byte
	for i := range 3000 {
		data := bytes.Repeat([]byte{byte(i)}, i)
		want = append(want, data...)
		if !in.Put(data, 10*time.Second) {
			t.Fatal("refused although the program reads")
		}
	}
	in.End(10 * time.Second)
	if !bytes.Equal(s.got.Bytes(), want) {
		t.Fatalf("%d of %d bytes arrived, or in another order", s.got.Len(), len(want))
	}
}

// Without a reader, input waits up to its limit. After that Put waits as long as something moves.
func TestInputWaitsForAProgramThatDoesNotRead(t *testing.T) {
	s := &slow{take: make(chan struct{})}
	in := NewInput(s)
	const wait = 200 * time.Millisecond
	paste := make([]byte, 64<<10)
	start := time.Now()
	for range maxInput / len(paste) {
		if !in.Put(paste, wait) {
			t.Fatal("refused below the limit")
		}
	}
	if time.Since(start) > wait {
		t.Fatal("typing had to wait for the program")
	}
	if in.Put(paste, wait) {
		t.Fatal("more than the limit waits")
	}
	taken := make(chan struct{})
	go func() {
		defer close(taken)
		for range len(paste)/inputPiece + 1 { // takes several times as long as Put waits for one
			time.Sleep(wait / 4)
			s.take <- struct{}{}
		}
	}()
	if !in.Put(paste, wait) {
		t.Fatal("refused although the program reads slowly")
	}
	start = time.Now()
	in.End(wait)
	if d := time.Since(start); d < wait/2 || d > 10*wait {
		t.Fatal("ending took", d)
	}
	<-taken
	close(s.take)
	<-in.done
}
