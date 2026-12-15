package devices

import (
	"context"
	"errors"
	"golang.org/x/sys/windows"
	"strings"
)

func enumerate(ctx context.Context, bus string) ([]Device, error) {
	set, err := windows.SetupDiGetClassDevsEx(nil, strings.ToUpper(bus), 0, windows.DIGCF_PRESENT|windows.DIGCF_ALLCLASSES, 0, "")
	if err != nil {
		return nil, err
	}
	defer set.Close()
	rows := []Device{}
	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info, err := set.EnumDeviceInfo(i)
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		id, err := set.DeviceInstanceID(info)
		if errors.Is(err, windows.ERROR_NO_SUCH_DEVINST) {
			continue
		}
		if err != nil {
			return nil, err
		}
		row := Device{ID: id, Bus: strings.ToUpper(bus)}
		property := func(key windows.SPDRP) string {
			value, err := set.DeviceRegistryProperty(info, key)
			if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				row.Permission = true
			}
			s, _ := value.(string)
			return s
		}
		row.Name = property(windows.SPDRP_FRIENDLYNAME)
		if row.Name == "" {
			row.Name = property(windows.SPDRP_DEVICEDESC)
		}
		row.Manufacturer = property(windows.SPDRP_MFG)
		if property(windows.SPDRP_CLASS) == "Display" {
			row.Kind = "display"
		}
		parts := strings.Split(id, `\`)
		if len(parts) > 1 {
			for _, part := range strings.Split(strings.ToUpper(parts[1]), "&") {
				switch {
				case strings.HasPrefix(part, "VID_"), strings.HasPrefix(part, "VEN_"):
					row.VendorID = part[4:]
				case strings.HasPrefix(part, "PID_"), strings.HasPrefix(part, "DEV_"):
					row.ProductID = part[4:]
				}
			}
		}
		rows = append(rows, row)
	}
}
