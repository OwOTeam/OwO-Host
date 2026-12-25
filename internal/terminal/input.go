package terminal

import (
	"io"
	"sync"
	"time"
)

const (
	maxInput   = 1 << 20 // typed or pasted, and not yet taken by the program
	inputPiece = 4 << 10 // written at once
)

// Input writes what is typed to a session at the program's pace. The connection goes on being read
// meanwhile, so its end is noticed even while the program takes nothing.
type Input struct {
	mu      sync.Mutex
	waiting []byte
	ended   bool
	more    chan struct{} // something was added, or the end
	room    chan struct{} // something was taken
	done    chan struct{}
}

func NewInput(session io.Writer) *Input {
	i := &Input{more: make(chan struct{}, 1), room: make(chan struct{}, 1), done: make(chan struct{})}
	go i.write(session)
	return i
}

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (i *Input) write(session io.Writer) {
	defer close(i.done)
	for {
		i.mu.Lock()
		piece, ended := i.waiting[:min(len(i.waiting), inputPiece)], i.ended
		i.waiting = i.waiting[len(piece):]
		i.mu.Unlock()
		if len(piece) == 0 {
			if ended {
				return
			}
			<-i.more
			continue
		}
		signal(i.room)
		session.Write(piece) // when it fails the session is ending, which its output tells
	}
}

// Put queues data. It waits only when too much is waiting already, and reports false when the
// program took nothing of it for limit.
func (i *Input) Put(data []byte, limit time.Duration) bool {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	for {
		i.mu.Lock()
		if len(i.waiting) == 0 || len(i.waiting)+len(data) <= maxInput {
			i.waiting = append(i.waiting, data...)
			i.mu.Unlock()
			signal(i.more)
			return true
		}
		i.mu.Unlock()
		select {
		case <-i.room:
			timer.Reset(limit)
		case <-timer.C:
			return false
		}
	}
}

// End says that nothing more comes and gives what is waiting a moment to be written. Closing the
// session ends a write that still waits after that.
func (i *Input) End(moment time.Duration) {
	i.mu.Lock()
	i.ended = true
	i.mu.Unlock()
	signal(i.more)
	select {
	case <-i.done:
	case <-time.After(moment):
	}
}
