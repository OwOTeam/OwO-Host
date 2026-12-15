package devices

import (
	"bufio"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

type names map[string]string

func loadIDs(bus string) names {
	out := names{}
	for _, dir := range []string{"/usr/share/hwdata", "/usr/share/misc", "/usr/share/usbutils"} {
		file, err := os.Open(filepath.Join(dir, bus+".ids"))
		if err != nil {
			continue
		}
		defer file.Close()
		vendor := ""
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" || line[0] == '#' {
				continue
			}
			child := line[0] == '\t'
			if strings.HasPrefix(line, "\t\t") {
				continue
			}
			fields := strings.Fields(line)
			if !child {
				vendor = ""
			}
			if len(fields) < 2 || len(fields[0]) != 4 {
				continue
			}
			if _, e := strconv.ParseUint(fields[0], 16, 16); e != nil {
				continue
			}
			id := hexID(fields[0])
			label := strings.Join(fields[1:], " ")
			if !child {
				vendor = id
				out[id] = label
			} else if vendor != "" {
				out[vendor+":"+id] = label
			}
		}
		break
	}
	return out
}

var usbNames = sync.OnceValue(func() names { return loadIDs("usb") })
var pciNames = sync.OnceValue(func() names { return loadIDs("pci") })

func enumerate(ctx context.Context, bus string) ([]Device, error) {
	var labels names
	if bus == "pci" {
		labels = pciNames()
	} else {
		labels = usbNames()
	}
	return scanFS(ctx, os.DirFS("/sys/bus"), bus, labels)
}
func scanFS(ctx context.Context, root fs.FS, bus string, labels names) ([]Device, error) {
	dir := bus + "/devices"
	entries, err := fs.ReadDir(root, dir)
	if err != nil {
		return nil, err
	}
	rows := []Device{}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		id := entry.Name()
		if bus == "usb" && strings.Contains(id, ":") {
			continue
		} // USB interface, already represented by its device.
		row := Device{ID: id, Bus: strings.ToUpper(bus)}
		base := dir + "/" + id
		attr := func(key string) string {
			b, e := fs.ReadFile(root, base+"/"+key)
			if errors.Is(e, fs.ErrPermission) {
				row.Permission = true
			}
			return strings.TrimSpace(string(b))
		}
		if bus == "usb" {
			row.VendorID = hexID(attr("idVendor"))
			row.ProductID = hexID(attr("idProduct"))
			row.Name = attr("product")
			row.Manufacturer = attr("manufacturer")
		} else {
			row.VendorID = hexID(attr("vendor"))
			row.ProductID = hexID(attr("device"))
			row.Name = attr("label")
			if strings.HasPrefix(attr("class"), "0x03") { // PCI base class 03: display controller
				row.Kind = "display"
			}
			if width, _ := strconv.Atoi(attr("current_link_width")); width > 0 {
				row.Bus = "PCIe"
			}
		}
		if row.Name == "" {
			row.Name = labels[row.VendorID+":"+row.ProductID]
		}
		if row.Manufacturer == "" {
			row.Manufacturer = labels[row.VendorID]
		}
		if _, e := fs.Stat(root, base); errors.Is(e, fs.ErrNotExist) {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}
