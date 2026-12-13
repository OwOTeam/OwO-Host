//go:build !linux && !windows

package pty

type PTY struct{}

func Start(Command, int, int) (*PTY, error) { return nil, ErrUnsupported }

func (*PTY) Read([]byte) (int, error)  { return 0, ErrUnsupported }
func (*PTY) Write([]byte) (int, error) { return 0, ErrUnsupported }
func (*PTY) Resize(int, int) error     { return ErrUnsupported }
func (*PTY) Close() error              { return nil }
