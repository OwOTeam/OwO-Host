package vmstats

import "owohost/internal/inventory"

// FromInventory lists the machines the inventory currently knows about.
func FromInventory(m *inventory.Monitor) func() []Machine {
	return func() []Machine {
		var out []Machine
		for _, v := range m.Snapshot().Machines {
			vcpus := 0
			if v.CPU != nil {
				vcpus = *v.CPU
			}
			memory := 0
			if v.Memory != nil {
				memory = *v.Memory
			}
			out = append(out, Machine{ID: v.ID, Path: v.Path, VCPUs: vcpus, MemoryMiB: memory, Running: v.Power == "poweredOn"})
		}
		return out
	}
}
