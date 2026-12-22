package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// usbHost builds a sysfs tree with a USB stick (sdb, two partitions), a USB disk that holds a
// system folder (sdc) and an internal NVMe drive, plus the udev records and the host mount table.
func usbHost(t *testing.T, mountinfo string) (*Agent, *fake, Paths) {
	a, f, p := newAgent(t)
	root := t.TempDir()
	p.Sys, p.UdevData, p.Mountinfo, p.Media, p.Proc = filepath.Join(root, "sys"), filepath.Join(root, "udev"), filepath.Join(root, "mountinfo"), filepath.Join(root, "media"), filepath.Join(root, "proc")
	a.Paths = p
	write := func(path, text string) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(text), 0o644)
	}
	device := func(name, devpath string, files map[string]string) {
		real := filepath.Join(p.Sys, "devices", devpath, "block", name)
		for file, text := range files {
			write(filepath.Join(real, file), text)
		}
		os.MkdirAll(filepath.Join(p.Sys, "block"), 0o755)
		os.Symlink(filepath.Join("..", "devices", devpath, "block", name), filepath.Join(p.Sys, "block", name))
	}
	stick := "pci0000:00/0000:00:14.0/usb2/2-1/2-1.4/2-1.4:1.0/host6/target6:0:0/6:0:0:0"
	device("sdb", stick, map[string]string{
		"size": "60063744", "dev": "8:16", "device/vendor": "SanDisk ", "device/model": "Ultra Fit\n",
		"sdb1/partition": "1", "sdb1/size": "1048576", "sdb1/dev": "8:17",
		"sdb2/partition": "2", "sdb2/size": "59000000", "sdb2/dev": "8:18",
	})
	device("sdc", "pci0000:00/0000:00:14.0/usb3/3-2/3-2:1.0/host7/target7:0:0/7:0:0:0", map[string]string{
		"size": "1000", "dev": "8:32", "sdc1/partition": "1", "sdc1/size": "900", "sdc1/dev": "8:33",
	})
	device("nvme0n1", "pci0000:00/0000:00:1d.0/0000:02:00.0/nvme/nvme0", map[string]string{"size": "1000", "dev": "259:0"})
	write(filepath.Join(p.UdevData, "b8:17"), "S:disk/by-uuid/1234\nE:ID_FS_TYPE=vfat\nE:ID_FS_LABEL=EFI\n")
	write(filepath.Join(p.UdevData, "b8:18"), "E:ID_FS_TYPE=exfat\nE:ID_FS_LABEL=My Files/2026\n")
	write(filepath.Join(p.UdevData, "b8:33"), "E:ID_FS_TYPE=ext4\n")
	write(p.Mountinfo, mountinfo)
	write(filepath.Join(p.Sys, "bus", "usb", "devices", "2-1.4", "remove"), "")
	return a, f, p
}

const hostMountinfo = "22 1 259:0 / / rw,relatime - ext4 /dev/nvme0n1 rw\n" +
	"90 22 8:33 / /srv/vms rw,relatime - ext4 /dev/sdc1 rw\n"

func TestUSBStorageListsOnlyDrivesOnUSBPorts(t *testing.T) {
	a, _, _ := usbHost(t, hostMountinfo+"91 22 8:17 / /media/alice/EFI\\040Boot rw - vfat /dev/sdb1 rw\n")
	code, answer := call(t, a, "GET", "/v1/usb", "")
	if code != 200 {
		t.Fatalf("%d %v", code, answer)
	}
	disks := answer["disks"].([]any)
	if len(disks) != 2 {
		t.Fatalf("the NVMe drive is not on a USB port: %v", disks)
	}
	stick := disks[0].(map[string]any)
	if stick["name"] != "sdb" || stick["port"] != "2-1.4" || stick["vendor"] != "SanDisk" || stick["model"] != "Ultra Fit" || stick["size"].(float64) != 60063744*512 || stick["system"] != false {
		t.Fatalf("%v", stick)
	}
	parts := stick["partitions"].([]any)
	first, second := parts[0].(map[string]any), parts[1].(map[string]any)
	if first["fsType"] != "vfat" || first["mounts"].([]any)[0] != "/media/alice/EFI Boot" || second["label"] != "My Files/2026" || second["mountable"] != true {
		t.Fatalf("%v", parts)
	}
	if disks[1].(map[string]any)["system"] != true {
		t.Fatal("a USB drive mounted at /srv/vms counts as a system drive")
	}
}

// btrfs has a device number of its own in the mount table; LUKS, LVM and RAID show only as holders;
// swap is not mounted at all.
func TestUSBDrivesInUseAreNotEjected(t *testing.T) {
	put := func(path, text string) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(text), 0o644)
	}
	for name, setUp := range map[string]func(p Paths){
		"btrfs on a system folder": func(p Paths) {
			put(p.Mountinfo, hostMountinfo+"91 22 0:47 /@ /srv/more rw shared:9 - btrfs /dev/sdb2 rw\n")
		},
		"btrfs over two drives": func(p Paths) { put(filepath.Join(p.Sys, "fs/btrfs/1234/devices/sdb2"), "") },
		"LUKS or LVM":           func(p Paths) { put(filepath.Join(p.Sys, "block/sdb/sdb2/holders/dm-0"), "") },
		"swap": func(p Paths) {
			put(filepath.Join(p.Proc, "swaps"), "Filename\tType\n/dev/sdb2     partition\t1\t0\t-2\n")
		},
	} {
		a, f, p := usbHost(t, hostMountinfo)
		setUp(p)
		if code, answer := call(t, a, "POST", "/v1/usb/eject", `{"disk":"sdb"}`); code != 403 || answer["error"] != "systemDisk" {
			t.Errorf("%s: %d %v", name, code, answer)
		}
		if deleted, _ := os.ReadFile(filepath.Join(p.Sys, "block", "sdb", "device", "delete")); len(deleted) > 0 || len(f.calls) > 0 {
			t.Errorf("%s: detached %q, ran %v", name, deleted, f.calls)
		}
	}
	// A btrfs stick in the media folder is shown as mounted and unmounted before it goes.
	a, f, p := usbHost(t, hostMountinfo+"91 22 0:47 / /media/owohost/Data rw - btrfs /dev/sdb2 rw\n")
	put(filepath.Join(p.Sys, "fs/btrfs/1234/devices/sdb2"), "")
	if code, answer := call(t, a, "POST", "/v1/usb/eject", `{"disk":"sdb"}`); code != 200 || !f.ran("systemd-umount --no-ask-password /media/owohost/Data") {
		t.Fatalf("%d %v, ran %v", code, answer, f.calls)
	}
}

func TestUSBLabelIsCutBetweenCharacters(t *testing.T) {
	a, _, _ := usbHost(t, hostMountinfo)
	name := filepath.Base(a.mountPoint(usbPart{Name: "sdb2", Label: strings.Repeat("备", 22)}))
	if name != strings.Repeat("备", 21) {
		t.Fatalf("%q", name)
	}
}

func TestUSBMountGoesThroughSystemdIntoTheMediaFolder(t *testing.T) {
	a, f, p := usbHost(t, hostMountinfo)
	code, answer := call(t, a, "POST", "/v1/usb/mount", `{"partition":"sdb2","readOnly":true}`)
	target := filepath.Join(p.Media, "My_Files_2026")
	if code != 200 || answer["mount"] != target {
		t.Fatalf("%d %v", code, answer)
	}
	want := "systemd-mount --no-ask-password --collect -o nosuid,nodev,ro,uid=1000,gid=1000,umask=022 /dev/sdb2 " + target
	if f.calls[len(f.calls)-1] != want {
		t.Fatalf("ran %v", f.calls)
	}
	// A folder that is in use gets another name.
	os.MkdirAll(target, 0o755)
	os.WriteFile(filepath.Join(target, "left.txt"), nil, 0o644)
	call(t, a, "POST", "/v1/usb/mount", `{"partition":"sdb2"}`)
	if !strings.HasSuffix(f.calls[len(f.calls)-1], target+"-2") {
		t.Fatalf("ran %v", f.calls)
	}
	for body, want := range map[string]string{
		`{"partition":"sdc1"}`:       "systemDisk",
		`{"partition":"nvme0n1"}`:    "notFound",
		`{"partition":"sdb9"}`:       "notFound",
		`{"partition":"sdb1","x":1}`: "invalid",
	} {
		if _, answer := call(t, a, "POST", "/v1/usb/mount", body); answer["error"] != want {
			t.Fatalf("%s: %v", body, answer)
		}
	}
}

func TestUSBUnmountSaysWhichProgramHoldsIt(t *testing.T) {
	mount := "/media/owohost/EFI"
	a, f, p := usbHost(t, hostMountinfo+"91 22 8:17 / "+mount+" rw - vfat /dev/sdb1 rw\n")
	os.MkdirAll(filepath.Join(p.Proc, "2140", "fd"), 0o755)
	os.WriteFile(filepath.Join(p.Proc, "2140", "comm"), []byte("vmware-vmx\n"), 0o644)
	os.Symlink(mount+"/disk.vmdk", filepath.Join(p.Proc, "2140", "fd", "7"))
	f.fail["systemd-umount --no-ask-password "+mount] = "target is busy"
	code, answer := call(t, a, "POST", "/v1/usb/unmount", `{"partition":"sdb1"}`)
	if code != 409 || answer["error"] != "inUse" || answer["detail"] != "vmware-vmx (2140)" {
		t.Fatalf("%d %v", code, answer)
	}
	if _, answer := call(t, a, "POST", "/v1/usb/unmount", `{"partition":"sdb2"}`); answer["error"] != "notMounted" {
		t.Fatalf("%v", answer)
	}
}

func TestUSBEjectUnmountsDetachesAndSwitchesOff(t *testing.T) {
	a, f, p := usbHost(t, hostMountinfo+"91 22 8:18 / /media/owohost/Data rw - exfat /dev/sdb2 rw\n")
	code, answer := call(t, a, "POST", "/v1/usb/eject", `{"disk":"sdb"}`)
	if code != 200 || answer["poweredOff"] != true {
		t.Fatalf("%d %v", code, answer)
	}
	if !f.ran("systemd-umount --no-ask-password /media/owohost/Data") || !f.ran("sync") {
		t.Fatalf("ran %v", f.calls)
	}
	deleted, _ := os.ReadFile(filepath.Join(p.Sys, "block", "sdb", "device", "delete"))
	removed, _ := os.ReadFile(filepath.Join(p.Sys, "bus", "usb", "devices", "2-1.4", "remove"))
	if string(deleted) != "1" || string(removed) != "1" {
		t.Fatalf("delete %q, remove %q", deleted, removed)
	}
	if _, answer := call(t, a, "POST", "/v1/usb/eject", `{"disk":"sdc"}`); answer["error"] != "systemDisk" {
		t.Fatalf("%v", answer)
	}
}
