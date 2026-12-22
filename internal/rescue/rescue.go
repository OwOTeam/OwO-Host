// Package rescue keeps a mistake in reading outside data from ending the whole panel. A panic in a
// goroutine stops the process, and with it every terminal, console and port forward; a background
// loop wraps each round in Do instead, logs what happened and goes on with the next one.
package rescue

import (
	"log/slog"
	"runtime/debug"
)

// Do runs one round of a background job. It needs no result: whoever reads the job's data keeps what
// the last good round left. work must release its locks with defer.
func Do(job string, work func()) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("a background job failed; it goes on with the next round", "job", job, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	work()
}
