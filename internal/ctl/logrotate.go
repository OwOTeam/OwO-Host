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
		if err := os.MkdirAll(filepath.Dir(w.Path), 0o700); err != nil {
			return 0, err
		}
		f, err := os.OpenFile(w.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return 0, err
		}
		info, _ := f.Stat()
		w.file, w.size = f, 0
		if info != nil {
			w.size = info.Size()
		}
	}
	if w.size >= w.Max {
		w.file.Close()
		w.file = nil
		if err := os.Rename(w.Path, w.Path+".1"); err != nil {
			return 0, err
		}
		w.mu.Unlock()
		n, err := w.Write(p)
		w.mu.Lock()
		return n, err
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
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
