package vmx

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

// Option is one setting the panel can change, described as data: each allowed value lists the
// .vmx keys it sets. A key set to "" is removed, so VMware uses its default; a key ending in ":"
// removes every key that starts with it, such as the devices of a USB controller.
type Option struct {
	ID      string            `json:"id"`
	Values  []string          `json:"values"`
	Default string            `json:"default"` // what the machine has when none of the keys is set
	NeedEFI bool              `json:"needEfi,omitempty"`
	keys    map[string][]pair // value -> settings
	read    func(f *File) string
}

type pair struct{ key, value string }

var ErrOption = errors.New("unknown option or value")

func flag(id, key string) Option {
	return Option{
		ID: id, Values: []string{"off", "on"}, Default: "off",
		keys: map[string][]pair{"on": {{key, "TRUE"}}, "off": {{key, ""}}},
		read: func(f *File) string {
			if f.truthy(key) {
				return "on"
			}
			return "off"
		},
	}
}

// Options are the settings the edit page offers beyond processor, memory and devices.
var Options = []Option{
	{
		ID: "firmware", Values: []string{"bios", "efi"}, Default: "bios",
		keys: map[string][]pair{"bios": {{"firmware", "bios"}, {"uefi.secureBoot.enabled", ""}}, "efi": {{"firmware", "efi"}}},
		read: func(f *File) string { return f.Hardware().Firmware },
	},
	func() Option {
		o := flag("secureBoot", "uefi.secureBoot.enabled")
		o.NeedEFI = true
		return o
	}(),
	{
		ID: "usb", Values: []string{"off", "2.0", "3.1"}, Default: "off",
		keys: map[string][]pair{
			// Devices VMware attached under a controller that goes away are dropped with it ("usb_xhci:").
			"off": {{"usb.present", "FALSE"}, {"ehci.present", "FALSE"}, {"usb_xhci.present", "FALSE"}, {"usb:", ""}, {"ehci:", ""}, {"usb_xhci:", ""}},
			"2.0": {{"usb.present", "TRUE"}, {"ehci.present", "TRUE"}, {"usb_xhci.present", "FALSE"}, {"usb_xhci:", ""}},
			"3.1": {{"usb.present", "TRUE"}, {"ehci.present", "TRUE"}, {"usb_xhci.present", "TRUE"}},
		},
		read: func(f *File) string {
			switch {
			case f.truthy("usb_xhci.present"):
				return "3.1"
			case f.truthy("usb.present") || f.truthy("ehci.present"):
				return "2.0"
			}
			return "off"
		},
	},
	{
		ID: "sound", Values: []string{"off", "on"}, Default: "off",
		keys: map[string][]pair{
			"on":  {{"sound.present", "TRUE"}, {"sound.virtualDev", "hdaudio"}, {"sound.autoDetect", "TRUE"}},
			"off": {{"sound.present", "FALSE"}},
		},
		read: func(f *File) string {
			if f.truthy("sound.present") {
				return "on"
			}
			return "off"
		},
	},
	flag("nestedVirtualization", "vhv.enable"),
	flag("performanceCounters", "vpmc.enable"),
	flag("iommu", "vvtd.enable"),
	flag("accel3d", "mks.enable3d"),
	{
		ID: "graphicsMemory", Values: []string{"default", "256", "512", "1024", "2048", "4096"}, Default: "default",
		keys: func() map[string][]pair {
			m := map[string][]pair{"default": {{"svga.graphicsMemoryKB", ""}}}
			for _, mib := range []string{"256", "512", "1024", "2048", "4096"} {
				n, _ := strconv.Atoi(mib)
				m[mib] = []pair{{"svga.graphicsMemoryKB", strconv.Itoa(n * 1024)}}
			}
			return m
		}(),
		read: func(f *File) string {
			if kb, ok := f.number("svga.graphicsMemoryKB", 0); ok {
				return strconv.Itoa(kb / 1024)
			}
			return "default"
		},
	},
	{
		ID: "bootDelay", Values: []string{"0", "2", "5", "10"}, Default: "0",
		keys: map[string][]pair{"0": {{"bios.bootDelay", ""}}, "2": {{"bios.bootDelay", "2000"}}, "5": {{"bios.bootDelay", "5000"}}, "10": {{"bios.bootDelay", "10000"}}},
		read: func(f *File) string {
			if ms, ok := f.number("bios.bootDelay", 0); ok {
				return strconv.Itoa(ms / 1000)
			}
			return "0"
		},
	},
	// Next power-on opens the firmware setup once; VMware clears the key itself afterwards.
	flag("enterSetup", "bios.forceSetupOnce"),
	// The web console: VMware's VNC server, on the loopback address only. The port and password
	// depend on the other machines, so manage fills them in (SetConsole).
	{
		ID: "console", Values: []string{"off", "on"}, Default: "off",
		keys: map[string][]pair{
			"on":  {{vncEnabled, "TRUE"}, {vncIP, "127.0.0.1"}},
			"off": {{vncEnabled, ""}, {vncIP, ""}, {vncPort, ""}, {vncPassword, ""}, {vncKey, ""}},
		},
		read: func(f *File) string {
			if f.truthy(vncEnabled) {
				return "on"
			}
			return "off"
		},
	},
}

const (
	vncEnabled  = "RemoteDisplay.vnc.enabled"
	vncIP       = "RemoteDisplay.vnc.ip"
	vncPort     = "RemoteDisplay.vnc.port"
	vncPassword = "RemoteDisplay.vnc.password"
	vncKey      = "RemoteDisplay.vnc.key" // VMware's encrypted copy of the password
)

// Console reads the web console settings; port is 0 when none is set.
func (f *File) Console() (on bool, port int, password string) {
	port, _ = f.number(vncPort, 0)
	password, _ = f.Get(vncPassword)
	return f.truthy(vncEnabled), port, password
}

// SetConsole sets the console's port and password. A new password drops VMware's copy, which it
// makes again from the password at the next power-on.
func (f *File) SetConsole(port int, password string) error {
	if _, _, current := f.Console(); current != password {
		f.Delete(vncKey)
		if err := f.Set(vncPassword, password); err != nil {
			return err
		}
	}
	return f.Set(vncPort, strconv.Itoa(port))
}

// VMware's VNC passes the mouse on only to a USB pointing device that reports where it is. The
// ordinary USB mouse reports movements, and without a USB controller there is only a PS/2 one.
const (
	usbMouse      = "mouse.vusb.enable"
	usbBasicMouse = "mouse.vusb.useBasicMouse"
)

// ConsolePointer reports whether the mouse works in the web console without help from the guest.
func (f *File) ConsolePointer() bool {
	basic, _ := f.Get(usbBasicMouse)
	return strings.EqualFold(basic, "FALSE") && f.OptionValues()["usb"] != "off"
}

// SetConsolePointer gives the machine that mouse, with a USB 2.0 controller if it has none.
func (f *File) SetConsolePointer() error {
	if f.OptionValues()["usb"] == "off" {
		if err := f.SetOption("usb", "2.0"); err != nil {
			return err
		}
	}
	return errors.Join(f.Set(usbMouse, "TRUE"), f.Set(usbBasicMouse, "FALSE"))
}

// OptionValues reads every option's current value; a value outside the list is shown as it is.
func (f *File) OptionValues() map[string]string {
	out := map[string]string{}
	for _, o := range Options {
		out[o.ID] = o.read(f)
	}
	return out
}

// SetOption applies one allowed value. Options that need UEFI are refused on a BIOS machine.
func (f *File) SetOption(id, value string) error {
	i := slices.IndexFunc(Options, func(o Option) bool { return o.ID == id })
	if i < 0 {
		return ErrOption
	}
	o := Options[i]
	settings, ok := o.keys[value]
	if !ok {
		return ErrOption
	}
	if o.NeedEFI && value != o.Default && f.Hardware().Firmware != "efi" {
		return ErrOption
	}
	for _, s := range settings {
		if s.value == "" && strings.HasSuffix(s.key, ":") {
			f.RemovePrefix(s.key)
			continue
		}
		if s.value == "" {
			f.Delete(s.key)
			continue
		}
		if err := f.Set(s.key, s.value); err != nil {
			return err
		}
	}
	return nil
}
