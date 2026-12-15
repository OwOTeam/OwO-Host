package devices

import (
	"os"
	"path/filepath"
)

// SMBIOSTable is the raw firmware table; only root may read it.
const SMBIOSTable = "/sys/firmware/dmi/tables/DMI"

func firmwareTable() ([]byte, error) { return os.ReadFile(SMBIOSTable) }

// dmiIDs reads what the kernel shows every user: enough for the board and BIOS when the full
// table needs root.
func dmiIDs() Firmware {
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join("/sys/class/dmi/id", name))
		return clean(string(b))
	}
	return Firmware{
		System: Part{read("sys_vendor"), read("product_name"), read("product_version")},
		Board:  Part{read("board_vendor"), read("board_name"), read("board_version")},
		BIOS:   BIOS{read("bios_vendor"), read("bios_version"), read("bios_date")},
	}
}
