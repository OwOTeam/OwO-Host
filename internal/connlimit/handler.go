package connlimit

import (
	"io"
	"net/http"
	"time"
)

// Stalls are how long a request may make no progress.
type Stalls struct {
	Write time.Duration // the client takes nothing of the answer
	Read  time.Duration // the client sends nothing of the body
}

var UsualStalls = Stalls{Write: 30 * time.Second, Read: time.Minute}

// Handler ends requests that stall. A deadline that h sets itself through http.ResponseController
// counts too, whichever comes first.
func (s Stalls) Handler(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := r.ContentLength != 0 && r.Body != nil
		// Over HTTP/1.1 the connection itself watches what is written. A stream of an HTTP/2
		// connection can stall alone, when its client grants it no more room.
		stream := r.ProtoMajor == 2
		if !body && !stream {
			h.ServeHTTP(w, r)
			return
		}
		pw := &writer{ResponseWriter: w, rc: http.NewResponseController(w), stalls: s, stream: stream}
		if body {
			if !stream {
				pw.armRead() // also ends reading what h leaves, which net/http does before it answers
			}
			copied := *r
			copied.Body = &reader{r.Body, pw}
			r = &copied
		}
		h.ServeHTTP(pw, r)
		if stream {
			pw.armWrite() // net/http sends the rest after h
		}
	})
}

// writer is used by one goroutine at a time, as every http.ResponseWriter.
type writer struct {
	http.ResponseWriter
	rc                    *http.ResponseController
	stalls                Stalls
	stream                bool
	readLimit, writeLimit time.Time // what h set
}

func (w *writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *writer) SetReadDeadline(t time.Time) error {
	w.readLimit = t
	if w.stream {
		return w.rc.SetReadDeadline(t)
	}
	return w.armRead()
}

func (w *writer) SetWriteDeadline(t time.Time) error {
	w.writeLimit = t
	return w.rc.SetWriteDeadline(t)
}

func (w *writer) armRead() error {
	return w.rc.SetReadDeadline(nearer(time.Now().Add(w.stalls.Read), w.readLimit))
}

func (w *writer) armWrite() {
	w.rc.SetWriteDeadline(nearer(time.Now().Add(w.stalls.Write), w.writeLimit))
}

// piece is what has to get through within one Write stall.
const piece = 16 << 10

func (w *writer) Write(p []byte) (int, error) {
	if !w.stream {
		return w.ResponseWriter.Write(p)
	}
	defer w.rc.SetWriteDeadline(w.writeLimit)
	done := 0
	for {
		w.armWrite()
		n, err := w.ResponseWriter.Write(p[done:min(len(p), done+piece)])
		done += n
		if err != nil || done == len(p) {
			return done, err
		}
	}
}

func (w *writer) Flush() { w.FlushError() }

func (w *writer) FlushError() error {
	if w.stream {
		w.armWrite()
		defer w.rc.SetWriteDeadline(w.writeLimit)
	}
	return w.rc.Flush()
}

type reader struct {
	io.ReadCloser
	w *writer
}

func (r *reader) Read(p []byte) (int, error) {
	r.w.armRead()
	n, err := r.ReadCloser.Read(p)
	if r.w.stream && err == nil {
		// A stream's deadline also ends a body that nobody is reading at the moment.
		r.w.rc.SetReadDeadline(r.w.readLimit)
	}
	return n, err
}
