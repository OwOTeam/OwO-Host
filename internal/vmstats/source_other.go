//go:build !linux && !windows

package vmstats

type unsupported struct{}

func (unsupported) CPUTime(string) (Reading, error) { return Reading{}, ErrUnsupported }

func NewSource() Source { return unsupported{} }
