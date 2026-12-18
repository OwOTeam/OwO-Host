package main

import (
	"context"
	"owohost/internal/alert"
	"owohost/internal/devices"
	"owohost/internal/i18n"
	"owohost/internal/journal"
)

// reportUSB keeps a USB device coming or going in the operations journal and, when turned on,
// sends it to the alert channels.
func reportUSB(ctx context.Context, c devices.Change, record *journal.Journal, alerts *alert.Manager, notices *alert.NoticeStore) {
	name := c.Device.Name
	if name == "" {
		name = c.Device.Manufacturer
	}
	if name == "" {
		name = i18n.T("Unnamed USB device")
	}
	detail := c.Device.ID
	if c.Device.VendorID != "" || c.Device.ProductID != "" {
		detail = c.Device.VendorID + ":" + c.Device.ProductID + " · " + c.Device.ID
	}
	device := any(name)
	if c.Device.Name == "" && c.Device.Manufacturer == "" {
		device = i18n.M("Unnamed USB device")
	}
	action, title := "usbAdded", i18n.T("USB device connected")
	if c.Kind == "removed" {
		action, title = "usbRemoved", i18n.T("USB device removed")
	}
	record.Add(journal.Entry{At: c.At, Kind: "device", VM: name, Action: action, Detail: detail, Result: "ok"})
	if notices.Get().USB {
		go alerts.Announce(ctx, alert.Event{Alert: alert.NewAlert("usb:"+c.Device.ID, alert.Info, i18n.M(title), i18n.M("%s (%s)", device, detail), c.At), At: c.At})
	}
}
