package agent

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"owohost/internal/hostadmin"
)

// USB storage: the drives plugged into a USB port, their partitions and where they are mounted.
// Only drives that hang off a USB port are touched, and only their mounts under the removable media
// folders; a USB drive that holds a system folder, or that something else has open, is listed but refused.

// usbDisk is one drive on a USB port.
type usbDisk struct {
	Name       string    `json:"name"` // sdb
	Port       string    `json:"port"` // the USB device it sits on, such as 2-1.4
	Vendor     string    `json:"vendor,omitempty"`
	Model      string    `json:"model,omitempty"`
	Size       int64     `json:"size"`
	System     bool      `json:"system"` // mounted somewhere other than the media folders, or held
	Partitions []usbPart `json:"partitions"`
}

// usbPart is a partition, or the whole drive when it holds a file system without a table.
type usbPart struct {
	Name      string   `json:"name"`
	Size      int64    `json:"size"`
	FSType    string   `json:"fsType,omitempty"`
	Label     string   `json:"label,omitempty"`
	Mounts    []string `json:"mounts"`
	Mountable bool     `json:"mountable"`
	dev       string   // major:minor
	held      bool     // in use in a way unmounting does not end: LUKS, LVM, RAID, swap
}

// mount is one line of the host's mount table.
type mount struct {
	dev, source, path string
}

// mountableTypes are the file systems the panel offers to mount. Encrypted or LVM members are not.
var mountableTypes = []string{"vfat", "exfat", "ntfs", "ntfs3", "ext2", "ext3", "ext4", "xfs", "btrfs", "f2fs", "iso9660", "udf", "hfsplus"}

// ownerTypes have no owners of their own: files show as the panel's user so its VMs can use them.
var ownerTypes = []string{"vfat", "exfat", "ntfs", "ntfs3"}

// mediaRoots are where removable drives are mounted, by the panel or by a desktop.
var mediaRoots = []string{"/media/", "/mnt/", "/run/media/"}

var (
	blockName = regexp.MustCompile(`^[a-z][a-z0-9]{1,15}$`)
	usbPort   = regexp.MustCompile(`^\d+-\d+(\.\d+)*$`)
)

func (a *Agent) usbStorage(r *http.Request) (any, error) {
	disks, err := a.scanUSB()
	if err != nil {
		return nil, err
	}
	return map[string]any{"schemaVersion": 1, "disks": disks}, nil
}

// scanUSB lists the drives on USB ports from sysfs, the udev database and the host's mount table.
func (a *Agent) scanUSB() ([]usbDisk, error) {
	mounts, err := a.hostMounts()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(a.Paths.Sys, "block"))
	if err != nil {
		return nil, err
	}
	disks := []usbDisk{}
	for _, e := range entries {
		name := e.Name()
		link, err := os.Readlink(filepath.Join(a.Paths.Sys, "block", name))
		if err != nil {
			continue
		}
		port := portOf(link)
		if port == "" || !blockName.MatchString(name) {
			continue
		}
		dir := filepath.Join(a.Paths.Sys, "block", name)
		d := usbDisk{Name: name, Port: port, Vendor: readTrim(dir, "device/vendor"), Model: readTrim(dir, "device/model"), Size: sectors(dir), Partitions: []usbPart{}}
		parts, _ := os.ReadDir(dir)
		for _, p := range parts {
			if strings.HasPrefix(p.Name(), name) && readTrim(dir, p.Name()+"/partition") != "" {
				d.Partitions = append(d.Partitions, a.partition(filepath.Join(dir, p.Name()), p.Name(), mounts))
			}
		}
		if len(d.Partitions) == 0 {
			// A stick formatted without a partition table: the drive itself holds the file system.
			if whole := a.partition(dir, name, mounts); whole.FSType != "" || len(whole.Mounts) > 0 || whole.held {
				d.Partitions = append(d.Partitions, whole)
			}
		}
		slices.SortFunc(d.Partitions, func(x, y usbPart) int { return strings.Compare(x.Name, y.Name) })
		for _, p := range d.Partitions {
			if p.held || slices.ContainsFunc(p.Mounts, func(m string) bool { return !underMedia(m) }) {
				d.System = true
			}
		}
		disks = append(disks, d)
	}
	return disks, nil
}

// portOf finds the USB device in a block device's sysfs path, such as 2-1.4 in
// ../devices/pci0000:00/0000:00:14.0/usb2/2-1/2-1.4/2-1.4:1.0/host6/.../block/sdb, or "".
func portOf(link string) string {
	port := ""
	for _, part := range strings.Split(link, "/") {
		if usbPort.MatchString(part) {
			port = part
		}
	}
	return port
}

func (a *Agent) partition(dir, name string, mounts []mount) usbPart {
	dev := readTrim(dir, "dev")
	p := usbPart{Name: name, Size: sectors(dir), Mounts: []string{}, dev: dev, held: a.held(dir, name)}
	for _, m := range mounts {
		// btrfs shows a device number of its own, but names the device it was mounted from.
		if m.dev == dev || m.source == "/dev/"+name {
			p.Mounts = append(p.Mounts, m.path)
		}
	}
	// A btrfs over several devices names only one of them.
	if members, _ := filepath.Glob(filepath.Join(a.Paths.Sys, "fs/btrfs/*/devices", name)); len(p.Mounts) == 0 && len(members) > 0 {
		p.held = true
	}
	props := a.udevProps(dev)
	p.FSType, p.Label = props["ID_FS_TYPE"], props["ID_FS_LABEL"]
	p.Mountable = slices.Contains(mountableTypes, p.FSType)
	return p
}

// held says whether another block device (LUKS, LVM, RAID) or swap uses the partition.
func (a *Agent) held(dir, name string) bool {
	if holders, _ := os.ReadDir(filepath.Join(dir, "holders")); len(holders) > 0 {
		return true
	}
	swaps, _ := os.ReadFile(filepath.Join(a.Paths.Proc, "swaps"))
	return slices.ContainsFunc(strings.Split(string(swaps), "\n"), func(line string) bool { return strings.HasPrefix(line, "/dev/"+name+" ") })
}

// udevProps reads what udev found out about a block device: its file system type and label.
func (a *Agent) udevProps(dev string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(filepath.Join(a.Paths.UdevData, "b"+dev))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		if key, value, ok := strings.Cut(strings.TrimPrefix(line, "E:"), "="); ok && strings.HasPrefix(line, "E:") {
			out[key] = value
		}
	}
	return out
}

// hostMounts reads the host's own mount table (PID 1), because this helper runs in a mount
// namespace of its own.
func (a *Agent) hostMounts() ([]mount, error) {
	data, err := os.ReadFile(a.Paths.Mountinfo)
	if err != nil {
		return nil, err
	}
	var out []mount
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		m := mount{dev: f[2], path: unescapeMount(f[4])}
		// After the separator: file system type, source, options.
		if i := slices.Index(f, "-"); i > 0 && len(f) > i+2 {
			m.source = unescapeMount(f[i+2])
		}
		out = append(out, m)
	}
	return out, nil
}

// unescapeMount turns the octal escapes of the mount table (\040 for a space) back into characters.
func unescapeMount(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func underMedia(path string) bool {
	return slices.ContainsFunc(mediaRoots, func(root string) bool { return strings.HasPrefix(path, root) })
}

func readTrim(dir, name string) string {
	data, _ := os.ReadFile(filepath.Join(dir, name))
	return strings.TrimSpace(string(data))
}

func sectors(dir string) int64 {
	n, _ := strconv.ParseInt(readTrim(dir, "size"), 10, 64)
	return n * 512
}

// findPart returns the USB drive and partition called name; a drive that holds a system folder is refused.
func (a *Agent) findPart(name string) (usbDisk, usbPart, error) {
	disks, err := a.scanUSB()
	if err != nil {
		return usbDisk{}, usbPart{}, err
	}
	for _, d := range disks {
		for _, p := range d.Partitions {
			if p.Name == name {
				if d.System {
					return d, p, hostadmin.Fail(http.StatusForbidden, "systemDisk")
				}
				return d, p, nil
			}
		}
	}
	return usbDisk{}, usbPart{}, hostadmin.Fail(http.StatusNotFound, "notFound")
}

func (a *Agent) mountUSB(r *http.Request) (any, error) {
	var body struct {
		Partition string `json:"partition"`
		ReadOnly  bool   `json:"readOnly"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	_, p, err := a.findPart(body.Partition)
	if err != nil {
		return nil, err
	}
	if len(p.Mounts) > 0 {
		return nil, hostadmin.Fail(http.StatusConflict, "mounted")
	}
	if !p.Mountable {
		return nil, hostadmin.Fail(http.StatusBadRequest, "fsType")
	}
	options := []string{"nosuid", "nodev"}
	if body.ReadOnly {
		options = append(options, "ro")
	}
	if slices.Contains(ownerTypes, p.FSType) {
		f, err := a.readAccounts()
		if err != nil {
			return nil, err
		}
		if u, ok := f.user(a.Self); ok {
			options = append(options, fmt.Sprintf("uid=%d", u.UID), fmt.Sprintf("gid=%d", u.GID), "umask=022")
		}
	}
	target := a.mountPoint(p)
	// systemd mounts it, so the mount lands in the host's namespace and not only in this helper's.
	if _, err := a.run(r.Context(), 60*time.Second, "", "mountFailed", "systemd-mount", "--no-ask-password", "--collect", "-o", strings.Join(options, ","), "/dev/"+p.Name, target); err != nil {
		return nil, err
	}
	return map[string]any{"schemaVersion": 1, "mount": target}, nil
}

// mountPoint picks a free folder under the panel's media folder, named after the label when there is one.
func (a *Agent) mountPoint(p usbPart) string {
	base := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, p.Label)
	base = strings.Trim(base, "._")
	if len(base) > 64 {
		base = strings.ToValidUTF8(base[:64], "") // the cut may split a character
	}
	if base == "" {
		base = p.Name
	}
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		target := filepath.Join(a.Paths.Media, name)
		if entries, err := os.ReadDir(target); os.IsNotExist(err) || (err == nil && len(entries) == 0) {
			return target
		}
	}
}

func (a *Agent) unmountUSB(r *http.Request) (any, error) {
	var body struct {
		Partition string `json:"partition"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	_, p, err := a.findPart(body.Partition)
	if err != nil {
		return nil, err
	}
	if len(p.Mounts) == 0 {
		return nil, hostadmin.Fail(http.StatusConflict, "notMounted")
	}
	if err := a.unmountAll(r.Context(), p); err != nil {
		return nil, err
	}
	return map[string]any{"schemaVersion": 1}, nil
}

// unmountAll unmounts every mount point of a partition and removes the folders the panel made.
// When a program still has files open there, it says which.
func (a *Agent) unmountAll(ctx context.Context, p usbPart) error {
	for _, m := range p.Mounts {
		if _, err := a.run(ctx, 60*time.Second, "", "unmountFailed", "systemd-umount", "--no-ask-password", m); err != nil {
			if users := a.usersOf(m); users != "" {
				return &hostadmin.Error{Status: http.StatusConflict, Code: "inUse", Detail: users}
			}
			return err
		}
		if strings.HasPrefix(m, a.Paths.Media+"/") {
			os.Remove(m) // only when empty
		}
	}
	return nil
}

// usersOf names the programs with a file, folder or working directory under path, such as
// "vmware-vmx (2140), bash (3301)".
func (a *Agent) usersOf(path string) string {
	procs, _ := os.ReadDir(a.Paths.Proc)
	var found []string
	inside := func(target string) bool { return target == path || strings.HasPrefix(target, path+"/") }
	for _, e := range procs {
		pid := e.Name()
		if _, err := strconv.Atoi(pid); err != nil {
			continue
		}
		dir := filepath.Join(a.Paths.Proc, pid)
		hit := false
		for _, link := range []string{"cwd", "root"} {
			if target, err := os.Readlink(filepath.Join(dir, link)); err == nil && inside(target) {
				hit = true
			}
		}
		if fds, err := os.ReadDir(filepath.Join(dir, "fd")); err == nil && !hit {
			for _, fd := range fds {
				if target, err := os.Readlink(filepath.Join(dir, "fd", fd.Name())); err == nil && inside(target) {
					hit = true
					break
				}
			}
		}
		if hit {
			found = append(found, fmt.Sprintf("%s (%s)", readTrim(dir, "comm"), pid))
		}
		if len(found) == 5 {
			found = append(found, "…")
			break
		}
	}
	return strings.Join(found, ", ")
}

func (a *Agent) ejectUSB(r *http.Request) (any, error) {
	var body struct {
		Disk string `json:"disk"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	disks, err := a.scanUSB()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(disks, func(d usbDisk) bool { return d.Name == body.Disk })
	if i < 0 {
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	d := disks[i]
	if d.System {
		return nil, hostadmin.Fail(http.StatusForbidden, "systemDisk")
	}
	for _, p := range d.Partitions {
		if err := a.unmountAll(r.Context(), p); err != nil {
			return nil, err
		}
	}
	a.run(r.Context(), 2*time.Minute, "", "syncFailed", "sync")
	// Detach the drive from the kernel, then switch the USB device off; once it is detached, data is safe.
	if err := os.WriteFile(filepath.Join(a.Paths.Sys, "block", d.Name, "device", "delete"), []byte("1"), 0o644); err != nil {
		return nil, &hostadmin.Error{Status: http.StatusBadGateway, Code: "ejectFailed", Detail: err.Error()}
	}
	off := os.WriteFile(filepath.Join(a.Paths.Sys, "bus", "usb", "devices", d.Port, "remove"), []byte("1"), 0o644) == nil
	return map[string]any{"schemaVersion": 1, "poweredOff": off}, nil
}
