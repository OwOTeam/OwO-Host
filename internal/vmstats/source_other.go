//go:build !linux && !windows

package vmstats

type unsupported struct{}

func (unsupported) Read(string) (Reading, error) { return Reading{}, ErrUnsupported }

func NewSource() Source { return unsupported{} }

func PacketSource() func() map[string]Packets { return nil }
