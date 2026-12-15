package vmstats

func NewSource() Source { return newProcfs("/proc") }

// PacketSource reads every connected virtual adapter; nil where the system has no such counters.
func PacketSource() func() map[string]Packets { return newProcfs("/proc").packets }
