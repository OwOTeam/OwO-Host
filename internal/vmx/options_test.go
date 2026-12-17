package vmx

import (
	"errors"
	"strings"
	"testing"
)

func TestOptionsRoundTrip(t *testing.T) {
	f := Parse(`displayName = "Lab"` + "\n" + `firmware = "efi"` + "\n" + `usb.present = "TRUE"` + "\n")
	got := f.OptionValues()
	if got["usb"] != "2.0" || got["firmware"] != "efi" || got["sound"] != "off" || got["graphicsMemory"] != "default" {
		t.Fatalf("%v", got)
	}
	for id, value := range map[string]string{"usb": "3.1", "sound": "on", "nestedVirtualization": "on", "graphicsMemory": "1024", "bootDelay": "5", "secureBoot": "on"} {
		if err := f.SetOption(id, value); err != nil {
			t.Fatal(id, err)
		}
		if f.OptionValues()[id] != value {
			t.Fatalf("%s: wrote %s, read %s", id, value, f.OptionValues()[id])
		}
	}
	text := f.String()
	for _, want := range []string{`usb_xhci.present = "TRUE"`, `vhv.enable = "TRUE"`, `svga.graphicsMemoryKB = "1048576"`, `bios.bootDelay = "5000"`, `uefi.secureBoot.enabled = "TRUE"`} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %s in\n%s", want, text)
		}
	}
	// Back to the default removes the key, and BIOS turns secure boot off with it.
	f.SetOption("graphicsMemory", "default")
	f.SetOption("firmware", "bios")
	if strings.Contains(f.String(), "graphicsMemoryKB") || strings.Contains(f.String(), "secureBoot") {
		t.Fatalf("%s", f.String())
	}
	if err := f.SetOption("secureBoot", "on"); !errors.Is(err, ErrOption) {
		t.Fatal("secure boot needs UEFI", err)
	}
	for _, bad := range [][2]string{{"usb", "4.0"}, {"vhv.enable", "on"}, {"displayName", "x"}} {
		if err := f.SetOption(bad[0], bad[1]); !errors.Is(err, ErrOption) {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestNICsAndBuses(t *testing.T) {
	f := Parse(`ethernet0.present = "TRUE"` + "\n" + `ethernet0.connectionType = "nat"` + "\n")
	if err := f.SetNICModel("ethernet0", "vmxnet3"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetNICVMnet("ethernet0", "vmnet2"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetNICMAC("ethernet0", "00:50:56:3A:01:02"); err != nil {
		t.Fatal(err)
	}
	nic := f.Hardware().NICs[0]
	if nic != (NIC{"ethernet0", "custom", "vmxnet3", "VMnet2", "00:50:56:3a:01:02"}) {
		t.Fatalf("%+v", nic)
	}
	for _, bad := range []error{f.SetNICModel("ethernet0", "pcnet"), f.SetNICVMnet("ethernet0", "../x"), f.SetNICMAC("ethernet0", "00:50:56:40:00:00"), f.SetNICMAC("ethernet0", "00:0c:29:00:00:01")} {
		if bad == nil {
			t.Error("an invalid value was accepted")
		}
	}
	f.SetNICMAC("ethernet0", "")
	f.SetNIC("ethernet0", "bridged")
	if nic := f.Hardware().NICs[0]; nic.MAC != "" || nic.VMnet != "" || nic.Type != "bridged" {
		t.Fatalf("%+v", nic)
	}
	for _, bus := range Buses {
		slot, err := f.AddDiskOn("x-"+bus+".vmdk", bus)
		if err != nil || !strings.HasPrefix(slot, map[string]string{"scsi": "scsi0:", "sata": "sata0:", "nvme": "nvme0:"}[bus]) {
			t.Fatal(bus, slot, err)
		}
	}
	if len(f.Hardware().Disks) != 3 {
		t.Fatalf("%+v", f.Hardware().Disks)
	}
}

// Turning USB 3.1 back to 2.0 drops the devices VMware attached under the 3.1 controller.
func TestUSBDropsDevicesOfARemovedController(t *testing.T) {
	f := Parse("usb.present = \"TRUE\"\nusb_xhci.present = \"TRUE\"\nusb_xhci:4.present = \"TRUE\"\nusb_xhci:4.deviceType = \"hid\"\nusb:1.present = \"TRUE\"\n")
	if err := f.SetOption("usb", "2.0"); err != nil {
		t.Fatal(err)
	}
	text := f.String()
	if strings.Contains(text, "usb_xhci:4") || !strings.Contains(text, "usb:1.present") {
		t.Fatalf("%s", text)
	}
}

func TestConsole(t *testing.T) {
	f := Parse(`displayName = "Lab"` + "\n")
	if on, port, _ := f.Console(); on || port != 0 {
		t.Fatal("a new machine has no console")
	}
	if err := f.SetOption("console", "on"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetConsole(5901, "Ab3dEf7h"); err != nil {
		t.Fatal(err)
	}
	if on, port, password := f.Console(); !on || port != 5901 || password != "Ab3dEf7h" {
		t.Fatalf("console %v %d %q", on, port, password)
	}
	if !strings.Contains(f.String(), `RemoteDisplay.vnc.ip = "127.0.0.1"`) {
		t.Fatalf("console must listen on loopback only:\n%s", f)
	}
	// VMware adds its encrypted copy at power-on; a new password must drop it, the same one keeps it.
	f.Set("RemoteDisplay.vnc.key", "abc")
	f.SetConsole(5902, "Ab3dEf7h")
	if _, ok := f.Get("RemoteDisplay.vnc.key"); !ok {
		t.Fatal("same password dropped VMware's key")
	}
	f.SetConsole(5902, "Zz9yXw8v")
	if _, ok := f.Get("RemoteDisplay.vnc.key"); ok {
		t.Fatal("new password kept VMware's old key")
	}
	f.Set("RemoteDisplay.vnc.key", "abc")
	f.SetOption("console", "off")
	if strings.Contains(f.String(), "RemoteDisplay") || f.OptionValues()["console"] != "off" {
		t.Fatalf("off left settings behind:\n%s", f)
	}
}
