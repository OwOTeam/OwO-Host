// Package vmx reads and edits VMware .vmx configuration text. It touches no files and has no dependencies.
package vmx

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// File keeps every line as the bytes it was read from, so comments and keys it does not know survive
// an edit in any encoding. Values are text: Get decodes them and Set encodes them.
type File struct {
	lines []string
	page  int // code page of the file, or pageUnknown
}

var ErrValue = errors.New("vmx values cannot hold quotes or line breaks")

func Parse(text string) *File {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	f := &File{lines: strings.Split(strings.TrimSuffix(text, "\n"), "\n"), page: pageUTF8}
	if name, named := f.Get(".encoding"); named {
		f.page = pageOf(name)
	} else if !utf8.ValidString(text) {
		f.page = pageSystem
	}
	return f
}

// Editable reports whether the panel knows the file's encoding. Changing any other could garble it.
func (f *File) Editable() bool { return f.page != pageUnknown }

// String is the file's content in its own encoding. It uses \n; VMware reads both line endings.
func (f *File) String() string { return strings.Join(f.lines, "\n") + "\n" }

func split(line string) (key, value string, ok bool) {
	k, v, found := strings.Cut(line, "=")
	k = strings.TrimSpace(k)
	if !found || k == "" || strings.HasPrefix(k, "#") {
		return "", "", false
	}
	v = strings.TrimSpace(v)
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		v = v[1 : len(v)-1]
	}
	return k, v, true
}

func (f *File) index(key string) int {
	for i, line := range f.lines {
		if k, _, ok := split(line); ok && strings.EqualFold(k, key) {
			return i
		}
	}
	return -1
}

// Get matches the key without regard to case, as VMware does.
func (f *File) Get(key string) (string, bool) {
	if i := f.index(key); i >= 0 {
		_, v, _ := split(f.lines[i])
		return decode(v, f.page), true
	}
	return "", false
}

func (f *File) Set(key, value string) error {
	if strings.ContainsAny(value, "\"\r\n") {
		return ErrValue
	}
	raw, ok := encode(value, f.page)
	if !ok {
		return ErrEncoding
	}
	line := key + ` = "` + raw + `"`
	if i := f.index(key); i >= 0 {
		f.lines[i] = line
	} else {
		f.lines = append(f.lines, line)
	}
	return nil
}

// Delete drops one key, so VMware falls back to its default.
func (f *File) Delete(key string) {
	if i := f.index(key); i >= 0 {
		f.lines = append(f.lines[:i], f.lines[i+1:]...)
	}
}

// RemovePrefix drops every key that starts with prefix, such as "scsi0:1.".
func (f *File) RemovePrefix(prefix string) {
	kept := f.lines[:0]
	for _, line := range f.lines {
		if k, _, ok := split(line); ok && len(k) >= len(prefix) && strings.EqualFold(k[:len(prefix)], prefix) {
			continue
		}
		kept = append(kept, line)
	}
	f.lines = kept
}

func (f *File) truthy(key string) bool {
	v, _ := f.Get(key)
	return strings.EqualFold(v, "TRUE")
}

// Hardware is the part of a configuration the panel shows and edits.
type Hardware struct {
	CPU       int
	MemoryMiB int
	Firmware  string // "bios" or "efi"
	Disks     []Disk
	CDs       []CD
	NICs      []NIC
}
type Disk struct{ Slot, File string }
type CD struct{ Slot, Image string }

// NIC is a network adapter: Type is the connection (nat, bridged, hostonly or custom), Model the
// emulated card, VMnet the network of a custom connection, MAC a fixed address or "" when generated.
type NIC struct{ Slot, Type, Model, VMnet, MAC string }

var (
	deviceSlot = regexp.MustCompile(`(?i)^((?:scsi|sata|ide|nvme)(\d+):(\d+))\.`)
	netSlot    = regexp.MustCompile(`(?i)^(ethernet\d+)\.`)
	slotName   = regexp.MustCompile(`^(?:(?:scsi|sata|ide|nvme)\d+:\d+|ethernet\d+)$`)
)

// SlotName reports whether s names a disk, CD/DVD or network slot the panel may change.
func SlotName(s string) bool {
	return slotName.MatchString(s)
}

func (f *File) Hardware() Hardware {
	h := Hardware{Firmware: "bios"}
	h.CPU, _ = f.number("numvcpus", 1)
	h.MemoryMiB, _ = f.number("memsize", 0)
	if v, _ := f.Get("firmware"); strings.EqualFold(v, "efi") {
		h.Firmware = "efi"
	}
	slots, nets := map[string]bool{}, map[string]bool{}
	for _, line := range f.lines {
		k, _, ok := split(line)
		if !ok {
			continue
		}
		if m := deviceSlot.FindStringSubmatch(k); m != nil {
			slots[strings.ToLower(m[1])] = true
		} else if m := netSlot.FindStringSubmatch(k); m != nil {
			nets[strings.ToLower(m[1])] = true
		}
	}
	for _, slot := range sortedSlots(slots) {
		if !f.truthy(slot + ".present") {
			continue
		}
		file, _ := f.Get(slot + ".fileName")
		kind, _ := f.Get(slot + ".deviceType")
		switch {
		case strings.Contains(strings.ToLower(kind), "cdrom"):
			h.CDs = append(h.CDs, CD{slot, file})
		case strings.HasSuffix(strings.ToLower(file), ".vmdk"):
			h.Disks = append(h.Disks, Disk{slot, file})
		}
	}
	for _, slot := range sortedSlots(nets) {
		if f.truthy(slot + ".present") {
			kind, _ := f.Get(slot + ".connectionType")
			if kind == "" {
				kind = "bridged"
			}
			model, _ := f.Get(slot + ".virtualDev")
			vnet, _ := f.Get(slot + ".vnet")
			mac := ""
			if t, _ := f.Get(slot + ".addressType"); strings.EqualFold(t, "static") {
				mac, _ = f.Get(slot + ".address")
			}
			h.NICs = append(h.NICs, NIC{slot, kind, model, vnet, mac})
		}
	}
	return h
}

func (f *File) number(key string, fallback int) (int, bool) {
	v, ok := f.Get(key)
	n, err := strconv.Atoi(v)
	if !ok || err != nil {
		return fallback, false
	}
	return n, true
}

// sortedSlots orders "scsi0:10" after "scsi0:2".
func sortedSlots(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := numbers(out[i]), numbers(out[j])
		if pa, pb := strings.TrimRight(out[i], "0123456789:"), strings.TrimRight(out[j], "0123456789:"); pa != pb {
			return pa < pb
		}
		for k := range a {
			if k < len(b) && a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		return false
	})
	return out
}

func numbers(s string) []int {
	var out []int
	for _, part := range regexp.MustCompile(`\d+`).FindAllString(s, -1) {
		n, _ := strconv.Atoi(part)
		out = append(out, n)
	}
	return out
}

func (f *File) SetCPU(n int) error {
	// One socket with n cores avoids client-edition socket limits.
	if err := f.Set("numvcpus", strconv.Itoa(n)); err != nil {
		return err
	}
	return f.Set("cpuid.coresPerSocket", strconv.Itoa(n))
}

func (f *File) SetMemory(mib int) error { return f.Set("memsize", strconv.Itoa(mib)) }

func (f *File) controller(name, device string) error {
	if f.truthy(name + ".present") {
		return nil
	}
	if err := f.Set(name+".present", "TRUE"); err != nil {
		return err
	}
	return f.Set(name+".virtualDev", device)
}

func (f *File) freeSlot(controller string, units int, reserved int) (string, bool) {
	for unit := range units {
		slot := fmt.Sprintf("%s:%d", controller, unit)
		if unit != reserved && !f.truthy(slot+".present") {
			return slot, true
		}
	}
	return "", false
}

var ErrNoSlot = errors.New("no free slot")

// AddDisk attaches file (relative to the .vmx or absolute) on the first free SCSI unit; unit 7 belongs to the controller.
func (f *File) AddDisk(file string) (string, error) { return f.AddDiskOn(file, "scsi") }

// Buses are where a new disk can go: SCSI (LSI Logic unless the machine has another), SATA or NVMe.
var Buses = []string{"scsi", "sata", "nvme"}

// AddDiskOn attaches file on the first free unit of bus.
func (f *File) AddDiskOn(file, bus string) (string, error) {
	controller, units, reserved := "scsi0", 16, 7
	var err error
	switch bus {
	case "scsi":
		err = f.controller("scsi0", "lsilogic")
	case "sata":
		controller, units, reserved = "sata0", 30, -1
		err = f.controller("sata0", "ahci")
	case "nvme":
		controller, units, reserved = "nvme0", 15, -1
		if !f.truthy("nvme0.present") {
			err = f.Set("nvme0.present", "TRUE")
		}
	default:
		return "", fmt.Errorf("unknown bus %q", bus)
	}
	if err != nil {
		return "", err
	}
	slot, ok := f.freeSlot(controller, units, reserved)
	if !ok {
		return "", ErrNoSlot
	}
	f.RemovePrefix(slot + ".")
	for k, v := range map[string]string{".present": "TRUE", ".fileName": file} {
		if err := f.Set(slot+k, v); err != nil {
			return "", err
		}
	}
	return slot, nil
}

// AddCD attaches a CD/DVD drive on the SATA controller. image "" leaves the drive empty.
func (f *File) AddCD(image string) (string, error) {
	if err := f.controller("sata0", "ahci"); err != nil {
		return "", err
	}
	slot, ok := f.freeSlot("sata0", 30, -1)
	if !ok {
		return "", ErrNoSlot
	}
	f.RemovePrefix(slot + ".")
	return slot, f.SetCD(slot, image)
}

// SetCD points an existing drive at an image file, or empties it.
func (f *File) SetCD(slot, image string) error {
	f.RemovePrefix(slot + ".")
	values := [][2]string{{".present", "TRUE"}, {".deviceType", "cdrom-image"}, {".fileName", image}, {".startConnected", "TRUE"}}
	if image == "" {
		values = [][2]string{{".present", "TRUE"}, {".deviceType", "cdrom-raw"}, {".autodetect", "TRUE"}, {".startConnected", "FALSE"}}
	}
	for _, kv := range values {
		if err := f.Set(slot+kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

var networks = map[string]bool{"nat": true, "bridged": true, "hostonly": true}

// NICModels are the network cards VMware emulates for current guests.
var NICModels = []string{"e1000e", "vmxnet3", "e1000"}

var (
	vmnetName = regexp.MustCompile(`^(?i)vmnet\d{1,3}$`)
	// VMware's range for static addresses: 00:50:56:00:00:00 to 00:50:56:3F:FF:FF.
	staticMAC = regexp.MustCompile(`^(?i)00:50:56:[0-3][0-9a-f]:[0-9a-f]{2}:[0-9a-f]{2}$`)
)

// SetNICModel changes the emulated card.
func (f *File) SetNICModel(slot, model string) error {
	if !slices.Contains(NICModels, model) {
		return fmt.Errorf("unknown model %q", model)
	}
	return f.Set(slot+".virtualDev", model)
}

// SetNICVMnet connects the adapter to a numbered virtual network, such as VMnet2.
func (f *File) SetNICVMnet(slot, vmnet string) error {
	if !vmnetName.MatchString(vmnet) {
		return fmt.Errorf("invalid virtual network %q", vmnet)
	}
	if err := f.Set(slot+".connectionType", "custom"); err != nil {
		return err
	}
	return f.Set(slot+".vnet", "VMnet"+vmnet[5:])
}

// SetNICMAC fixes the address, or lets VMware generate one again when mac is "".
func (f *File) SetNICMAC(slot, mac string) error {
	if mac == "" {
		f.Delete(slot + ".address")
		return f.Set(slot+".addressType", "generated")
	}
	if !staticMAC.MatchString(mac) {
		return fmt.Errorf("address %q is outside VMware's static range", mac)
	}
	if err := f.Set(slot+".addressType", "static"); err != nil {
		return err
	}
	return f.Set(slot+".address", strings.ToLower(mac))
}

func ValidNetwork(kind string) bool { return networks[kind] }

func (f *File) AddNIC(kind string) (string, error) {
	for n := range 10 {
		slot := fmt.Sprintf("ethernet%d", n)
		if !f.truthy(slot + ".present") {
			f.RemovePrefix(slot + ".")
			return slot, f.setNIC(slot, kind, true)
		}
	}
	return "", ErrNoSlot
}

func (f *File) SetNIC(slot, kind string) error { return f.setNIC(slot, kind, false) }

func (f *File) setNIC(slot, kind string, create bool) error {
	if !networks[kind] {
		return fmt.Errorf("unknown network type %q", kind)
	}
	values := [][2]string{{".connectionType", kind}}
	f.Delete(slot + ".vnet")
	if create {
		values = append([][2]string{{".present", "TRUE"}, {".virtualDev", "e1000e"}, {".addressType", "generated"}, {".startConnected", "TRUE"}}, values...)
	}
	for _, kv := range values {
		if err := f.Set(slot+kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

// Remove detaches a disk, drive or adapter. A disk's .vmdk files stay on the host.
func (f *File) Remove(slot string) { f.RemovePrefix(slot + ".") }

// Spec describes a new machine.
type Spec struct {
	Name, Guest, Firmware, Network string
	CPU, MemoryMiB                 int
	DiskFile                       string // relative to the .vmx
	Image                          string // path of an installer ISO, or empty
}

// hardwareVersion 19 opens in Workstation 16.2 and every later release.
const hardwareVersion = "19"

func New(s Spec) (*File, error) {
	f := Parse(".encoding = \"UTF-8\"\n")
	bus, device := "scsi", "lsilogic"
	switch {
	case strings.HasPrefix(s.Guest, "windows11"):
		bus = "nvme" // what Workstation itself gives Windows 11
	case strings.HasPrefix(s.Guest, "windows"):
		device = "lsisas1068"
	}
	for _, kv := range [][2]string{
		{"config.version", "8"}, {"virtualHW.version", hardwareVersion},
		{"displayName", s.Name}, {"guestOS", s.Guest},
		{"firmware", s.Firmware}, {"vmci0.present", "TRUE"}, {"pciBridge0.present", "TRUE"},
		// Workstation sets this timer too. Without it Windows 11 often hangs at its logo on hosts that run Hyper-V.
		{"hpet0.present", "TRUE"},
	} {
		if err := f.Set(kv[0], kv[1]); err != nil {
			return nil, err
		}
	}
	// Without these root ports VMware has no PCIe slot for the network adapter and the VM crashes at power on.
	for _, port := range []string{"pciBridge4", "pciBridge5", "pciBridge6", "pciBridge7"} {
		for _, kv := range [][2]string{{".present", "TRUE"}, {".virtualDev", "pcieRootPort"}, {".functions", "8"}} {
			if err := f.Set(port+kv[0], kv[1]); err != nil {
				return nil, err
			}
		}
	}
	if err := errors.Join(f.SetCPU(s.CPU), f.SetMemory(s.MemoryMiB)); err != nil {
		return nil, err
	}
	if bus == "scsi" {
		if err := f.controller("scsi0", device); err != nil {
			return nil, err
		}
	}
	if _, err := f.AddDiskOn(s.DiskFile, bus); err != nil {
		return nil, err
	}
	if _, err := f.AddCD(s.Image); err != nil {
		return nil, err
	}
	if _, err := f.AddNIC(s.Network); err != nil {
		return nil, err
	}
	return f, nil
}

var capacity = regexp.MustCompile(`(?m)^RW (\d+) `)

// DiskBytes adds up the extents of a virtual disk from the head of its .vmdk file: a text descriptor,
// or the descriptor embedded in a monolithic sparse file. ok is false when none is found.
func DiskBytes(head []byte) (bytes int64, ok bool) {
	for _, m := range capacity.FindAllSubmatch(head, -1) {
		sectors, err := strconv.ParseInt(string(m[1]), 10, 64)
		if err != nil {
			return 0, false
		}
		bytes += sectors * 512
		ok = true
	}
	return bytes, ok
}
