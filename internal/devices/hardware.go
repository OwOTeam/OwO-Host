package devices

import (
	"context"
	"errors"
	"io/fs"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
)

// Hardware is the device page's summary of the machine. Graphics cards are not here: the page
// takes them from the live PCI list.
type Hardware struct {
	SchemaVersion int    `json:"schemaVersion"`
	System        Part   `json:"system"`
	Board         Part   `json:"board"`
	BIOS          BIOS   `json:"bios"`
	CPU           CPU    `json:"cpu"`
	Memory        Memory `json:"memory"`
}

// CPU sums up the processors. MaxMHz is the highest boost clock the system reports; BaseMHz is
// the clock the firmware booted at.
type CPU struct {
	Model   string `json:"model,omitempty"`
	Sockets int    `json:"sockets,omitempty"`
	Cores   int    `json:"cores,omitempty"`
	Threads int    `json:"threads,omitempty"`
	MaxMHz  int    `json:"maxMHz,omitempty"`
	BaseMHz int    `json:"baseMHz,omitempty"`
}

// Memory is what the system can use and the modules behind it. Status says whether the
// module list could be read: ready, denied (Linux without the admin helper) or unavailable.
type Memory struct {
	Total   uint64   `json:"total,omitempty"`
	Slots   int      `json:"slots,omitempty"`
	Modules []Module `json:"modules"`
	Status  string   `json:"status"`
}

// FirmwareReader asks someone with more rights for the parsed table: the root helper on Linux.
type FirmwareReader func(context.Context) (Firmware, error)

// ReadHardware reads the table itself and, when that is refused, asks helper (which may be nil).
func ReadHardware(ctx context.Context, helper FirmwareReader) Hardware {
	f, status := readFirmware(ctx, helper)
	if status != "ready" {
		f = dmiIDs()
	}
	h := Hardware{SchemaVersion: 1, System: f.System, Board: f.Board, BIOS: f.BIOS}
	h.CPU = cpuSummary(ctx, f.Processors)
	h.Memory = Memory{Slots: f.Slots, Modules: f.Modules, Status: status}
	if h.Memory.Modules == nil {
		h.Memory.Modules = []Module{}
	}
	if v, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		h.Memory.Total = v.Total
	}
	return h
}

func readFirmware(ctx context.Context, helper FirmwareReader) (Firmware, string) {
	table, err := firmwareTable()
	if err == nil {
		return ParseSMBIOS(table), "ready"
	}
	if !errors.Is(err, fs.ErrPermission) {
		return Firmware{}, "unavailable"
	}
	if helper != nil {
		if f, err := helper(ctx); err == nil {
			return f, "ready"
		}
	}
	return Firmware{}, "denied"
}

// cpuSummary takes the model and clocks from the system and the base clock from the firmware.
func cpuSummary(ctx context.Context, sockets []Processor) CPU {
	var c CPU
	infos, _ := cpu.InfoWithContext(ctx)
	packages := map[string]bool{}
	for _, info := range infos {
		if c.Model == "" {
			c.Model = clean(info.ModelName)
		}
		packages[info.PhysicalID] = true
		c.MaxMHz = max(c.MaxMHz, int(info.Mhz))
	}
	c.Sockets = len(packages)
	if len(sockets) > 0 {
		c.Sockets = len(sockets)
		c.BaseMHz = sockets[0].CurrentMHz
		if c.Model == "" {
			c.Model = sockets[0].Model
		}
	}
	c.Cores, _ = cpu.CountsWithContext(ctx, false)
	c.Threads, _ = cpu.CountsWithContext(ctx, true)
	return c
}
