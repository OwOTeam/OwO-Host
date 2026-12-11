package vmx

import (
	"strings"
	"testing"
)

const sample = `.encoding = "UTF-8"
# kept as is
displayName = "Lab"
numvcpus = "2"
memsize = "4096"
scsi0.present = "TRUE"
scsi0:0.present = "TRUE"
scsi0:0.fileName = "Lab.vmdk"
scsi0:10.present = "TRUE"
scsi0:10.fileName = "Lab-2.vmdk"
sata0:0.present = "TRUE"
sata0:0.deviceType = "cdrom-image"
sata0:0.fileName = "C:\isos\debian.iso"
ethernet0.present = "TRUE"
ethernet0.connectionType = "nat"
ethernet1.present = "FALSE"
`

func TestHardwareReadsDevicesInOrder(t *testing.T) {
	h := Parse(sample).Hardware()
	if h.CPU != 2 || h.MemoryMiB != 4096 || h.Firmware != "bios" {
		t.Fatalf("%+v", h)
	}
	if len(h.Disks) != 2 || h.Disks[0].Slot != "scsi0:0" || h.Disks[1].Slot != "scsi0:10" {
		t.Fatalf("disks %+v", h.Disks)
	}
	if len(h.CDs) != 1 || h.CDs[0].Image != `C:\isos\debian.iso` {
		t.Fatalf("cds %+v", h.CDs)
	}
	if len(h.NICs) != 1 || h.NICs[0].Type != "nat" {
		t.Fatalf("nics %+v", h.NICs)
	}
}

func TestEditKeepsUnknownLinesAndKeyCase(t *testing.T) {
	f := Parse(sample)
	if err := f.SetMemory(8192); err != nil {
		t.Fatal(err)
	}
	if err := f.Set("NUMVCPUS", "4"); err != nil {
		t.Fatal(err)
	}
	out := f.String()
	for _, want := range []string{"# kept as is", `memsize = "8192"`, `NUMVCPUS = "4"`, `displayName = "Lab"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("lost %q in\n%s", want, out)
		}
	}
	if strings.Count(strings.ToLower(out), "numvcpus") != 1 {
		t.Fatal("a differently cased key was added twice")
	}
	if f.Set("displayName", `a"b`) != ErrValue {
		t.Fatal("a quote would break the file")
	}
}

func TestAddAndRemoveDevices(t *testing.T) {
	f := Parse(sample)
	slot, err := f.AddDisk("Lab-3.vmdk")
	if err != nil || slot != "scsi0:1" {
		t.Fatal(slot, err)
	}
	if cd, err := f.AddCD(""); err != nil || cd != "sata0:1" {
		t.Fatal(cd, err)
	}
	if nic, err := f.AddNIC("hostonly"); err != nil || nic != "ethernet1" {
		t.Fatal(nic, err)
	}
	f.Remove("scsi0:10")
	if err := f.SetCD("sata0:0", ""); err != nil {
		t.Fatal(err)
	}
	h := f.Hardware()
	if len(h.Disks) != 2 || h.Disks[1].Slot != "scsi0:1" || len(h.CDs) != 2 || h.CDs[0].Image != "" || len(h.NICs) != 2 || h.NICs[1].Type != "hostonly" {
		t.Fatalf("%+v", h)
	}
	if strings.Contains(f.String(), "scsi0:10") {
		t.Fatal("a removed disk left keys behind")
	}
	if f.SetNIC("ethernet0", "wifi") == nil {
		t.Fatal("unknown network type accepted")
	}
}

func TestAddDiskSkipsControllerUnit(t *testing.T) {
	f := Parse("scsi0.present = \"TRUE\"\n")
	for range 7 {
		if _, err := f.AddDisk("d.vmdk"); err != nil {
			t.Fatal(err)
		}
	}
	if slot, _ := f.AddDisk("d.vmdk"); slot != "scsi0:8" {
		t.Fatalf("unit 7 is the controller, got %s", slot)
	}
}

func TestNewMachineIsComplete(t *testing.T) {
	f, err := New(Spec{Name: "Lab", Guest: "ubuntu-64", Firmware: "efi", Network: "nat", CPU: 2, MemoryMiB: 2048, DiskFile: "Lab.vmdk", Image: "/images/u.iso"})
	if err != nil {
		t.Fatal(err)
	}
	h := f.Hardware()
	if h.CPU != 2 || h.MemoryMiB != 2048 || h.Firmware != "efi" || len(h.Disks) != 1 || h.Disks[0].File != "Lab.vmdk" || h.CDs[0].Image != "/images/u.iso" || len(h.NICs) != 1 {
		t.Fatalf("%+v", h)
	}
	for _, want := range []string{`displayName = "Lab"`, `guestOS = "ubuntu-64"`, `scsi0.virtualDev = "lsilogic"`, `cpuid.coresPerSocket = "2"`, `pciBridge0.present = "TRUE"`, `pciBridge7.virtualDev = "pcieRootPort"`} {
		if !strings.Contains(f.String(), want) {
			t.Fatalf("missing %s in\n%s", want, f)
		}
	}
	if _, err := New(Spec{Name: `a"b`, Guest: "ubuntu-64"}); err == nil {
		t.Fatal("a quote in the name must be refused")
	}
}

func TestDiskBytes(t *testing.T) {
	text := "# Disk DescriptorFile\nRW 83886080 SPARSE \"a-s001.vmdk\"\nRW 100 SPARSE \"a-s002.vmdk\"\n"
	n, ok := DiskBytes([]byte("\x00\x01binary\n" + text))
	if !ok || n != (83886080+100)*512 {
		t.Fatal(n, ok)
	}
	if _, ok := DiskBytes([]byte("nothing")); ok {
		t.Fatal("no extent")
	}
}
