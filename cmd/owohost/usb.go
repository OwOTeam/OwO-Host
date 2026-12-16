package main

import (
	"context"
	"owohost/internal/alert"
	"owohost/internal/devices"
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
		name = "未命名 USB 设备"
	}
	detail := c.Device.ID
	if c.Device.VendorID != "" || c.Device.ProductID != "" {
		detail = c.Device.VendorID + ":" + c.Device.ProductID + " · " + c.Device.ID
	}
	action, title := "usbAdded", "USB 设备已接入"
	if c.Kind == "removed" {
		action, title = "usbRemoved", "USB 设备已移除"
	}
	record.Add(journal.Entry{At: c.At, Kind: "device", VM: name, Action: action, Detail: detail, Result: "ok"})
	if notices.Get().USB {
		go alerts.Announce(ctx, alert.Event{Alert: alert.Alert{Key: "usb:" + c.Device.ID, Severity: alert.Info, Title: title, Detail: name + "（" + detail + "）", Since: c.At}, At: c.At})
	}
}
