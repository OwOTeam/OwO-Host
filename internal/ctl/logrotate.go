package ctl

import (
	"os"
	"path/filepath"
	"sync"
)

// RotatingWriter appends to a log file and keeps one older copy when the file gets too big.
type RotatingWriter struct {
	Path string
	Max  int64

	mu   sync.Mutex
	file *os.File
	size int64
}

func (w *RotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	if w.size >= w.Max {
		w.file.Close()
		w.file = nil
		// On Windows the file cannot be renamed while someone reads it (owohostctl logs -f). An error
		// here would end the child's output for good, so keep appending and try again after another Max.
		kept := os.Rename(w.Path, w.Path+".1") != nil
		if err := w.open(); err != nil {
			return 0, err
		}
		if kept {
			w.size = 0
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *RotatingWriter) open() error {
	if err := os.MkdirAll(filepath.Dir(w.Path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(w.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	w.file, w.size = f, 0
	if info, err := f.Stat(); err == nil {
		w.size = info.Size()
	}
	return nil
}

func (w *RotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}
