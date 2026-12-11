package vmstats

func NewSource() Source { return newProcfs("/proc") }
