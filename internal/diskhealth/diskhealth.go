// Package diskhealth reads what a drive says about itself, as reported by smartctl, and judges it.
package diskhealth

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// Levels, from good to bad. Unknown means the drive did not say.
const (
	OK       = "ok"
	Warning  = "warning"
	Critical = "critical"
	Unknown  = "unknown"
)

// Problems the page and the alerts name.
const (
	ProblemFailing       = "failing"       // the drive predicts its own failure
	ProblemPending       = "pending"       // sectors it could not read and has not replaced
	ProblemUncorrectable = "uncorrectable" // sectors lost for good
	ProblemReallocated   = "reallocated"   // sectors already replaced by spares; worth watching
	ProblemSpare         = "spare"         // an SSD is running out of spare blocks
	ProblemWear          = "wear"          // an SSD is past its rated writes
	ProblemMedia         = "media"         // an SSD lost data
	ProblemHot           = "hot"
)

// Disk is one physical drive. Pointers are nil when the drive does not report the value.
type Disk struct {
	Device       string   `json:"device"`
	Model        string   `json:"model"`
	Serial       string   `json:"serial"`
	Kind         string   `json:"kind"` // "hdd", "ssd", "nvme" or ""
	Capacity     uint64   `json:"capacity"`
	Level        string   `json:"level"`
	Problems     []string `json:"problems"`
	Temperature  *int     `json:"temperature"`
	TooHot       int      `json:"tooHot"` // degrees from which the temperature is a problem
	PowerOnHours *int64   `json:"powerOnHours"`
	Written      *uint64  `json:"written"` // bytes
	Wear         *int     `json:"wear"`    // percent of the rated writes used
	Spare        *int     `json:"spare"`   // percent of spare blocks left
	Reallocated  *int64   `json:"reallocated"`
	Pending      *int64   `json:"pending"`
	Lost         *int64   `json:"uncorrectable"`
	MediaErrors  *int64   `json:"mediaErrors"`
	// Standby means the drive sleeps and was left alone; the values are from before.
	Standby bool `json:"standby"`

	// Details for the drive's own page; empty or nil when the drive does not say.
	Firmware        string      `json:"firmware"`
	Interface       string      `json:"interface"` // such as "SATA 3.3" or "NVMe 1.4"
	LinkSpeed       string      `json:"linkSpeed"` // the fastest the drive supports, such as "6.0 Gb/s"
	LinkSpeedNow    string      `json:"linkSpeedNow"`
	FormFactor      string      `json:"formFactor"`
	RPM             *int        `json:"rpm"`
	PowerCycles     *int64      `json:"powerCycles"`
	UnsafeShutdowns *int64      `json:"unsafeShutdowns"`
	Read            *uint64     `json:"read"`      // bytes
	CRCErrors       *int64      `json:"crcErrors"` // transfer errors on the cable or connector
	ErrorLog        *int64      `json:"errorLog"`  // NVMe error log entries over the drive's life
	WarmMinutes     *int64      `json:"warmMinutes"`
	HotMinutes      *int64      `json:"hotMinutes"` // NVMe minutes past its warning and critical temperatures
	Attributes      []Attribute `json:"attributes"`
	SelfTests       []SelfTest  `json:"selfTests"`
}

// Attribute is one row of an ATA drive's SMART table.
type Attribute struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Value      int    `json:"value"`
	Worst      int    `json:"worst"`
	Threshold  int    `json:"threshold"`
	Raw        string `json:"raw"`
	Prefailure bool   `json:"prefailure"` // falling to the threshold predicts failure
	Failed     string `json:"failed"`     // "now" or "past" once the value reached the threshold
}

// SelfTest is one entry of the drive's self-test log, newest first.
type SelfTest struct {
	Type   string `json:"type"`
	Result string `json:"result"`
	Passed bool   `json:"passed"`
	Hours  int64  `json:"hours"` // power-on hours when it ran
}

// MaxSelfTests keeps the page to the recent ones; drives log up to 21.
const MaxSelfTests = 10

// Report is the answer of the privileged helper.
type Report struct {
	Installed bool   `json:"installed"` // smartctl is there
	Disks     []Disk `json:"disks"`
}

// Device is a drive smartctl can ask.
type Device struct{ Name, Type string }

// ScanArgs and Args are smartctl's arguments. Only what the page shows is read: some USB bridges
// take a minute over the error logs that -a and -x add, while the self-test log is one short page.
// A sleeping drive is not woken.
var ScanArgs = []string{"--scan", "-j"}

func Args(d Device) []string {
	args := []string{"-j", "-n", "standby", "-H", "-i", "-A", "-l", "selftest"}
	if d.Type != "nvme" {
		args = append(args, "-l", "devstat")
	}
	if strings.Contains(d.Type, ",") { // a drive behind a controller, such as megaraid,4
		args = append(args, "-d", d.Type)
	}
	return append(args, d.Name)
}

// ParseScan lists the drives in the output of ScanArgs.
func ParseScan(out string) []Device {
	var answer struct{ Devices []Device }
	if decode(out, &answer) != nil {
		return nil
	}
	var found []Device
	for _, d := range answer.Devices {
		if strings.HasPrefix(d.Name, "/dev/") && !strings.ContainsAny(d.Name, " \t\r\n") {
			found = append(found, d)
		}
	}
	return found
}

// decode reads the JSON in smartctl's output, which may have warnings around it.
func decode(out string, v any) error {
	start, end := strings.IndexByte(out, '{'), strings.LastIndexByte(out, '}')
	if start < 0 || end < start {
		return errors.New("no answer from smartctl")
	}
	return json.Unmarshal([]byte(out[start:end+1]), v)
}

type smart struct {
	Smartctl struct {
		Messages []struct{ String string }
	}
	Device      struct{ Type, Protocol string }
	Model       string                  `json:"model_name"`
	Product     string                  `json:"scsi_model_name"`
	Serial      string                  `json:"serial_number"`
	Firmware    string                  `json:"firmware_version"`
	Revision    string                  `json:"scsi_revision"`
	Capacity    struct{ Bytes uint64 }  `json:"user_capacity"`
	NVMeSize    uint64                  `json:"nvme_total_capacity"`
	NVMeVersion struct{ String string } `json:"nvme_version"`
	SATA        struct{ String string } `json:"sata_version"`
	Speed       struct {
		Max, Current struct{ String string }
	} `json:"interface_speed"`
	FormFactor  struct{ Name string }  `json:"form_factor"`
	Rotation    *int                   `json:"rotation_rate"`
	Block       uint64                 `json:"logical_block_size"`
	Status      *struct{ Passed bool } `json:"smart_status"`
	Heat        *struct{ Current int } `json:"temperature"`
	PowerOn     *struct{ Hours int64 } `json:"power_on_time"`
	PowerCycles *int64                 `json:"power_cycle_count"`
	ATA         struct {
		Table []struct {
			ID           int
			Name         string
			Value, Worst int
			Thresh       int
			WhenFailed   string `json:"when_failed"`
			Flags        struct{ Prefailure bool }
			Raw          struct {
				Value  int64
				String string
			}
		}
	} `json:"ata_smart_attributes"`
	ATATests struct {
		Standard struct {
			Table []struct {
				Type   struct{ String string }
				Status struct {
					String string
					Passed *bool
				}
				Hours int64 `json:"lifetime_hours"`
			}
		}
	} `json:"ata_smart_self_test_log"`
	NVMeTests struct {
		Table []struct {
			Code   struct{ String string } `json:"self_test_code"`
			Result struct {
				Value  int
				String string
			} `json:"self_test_result"`
			Hours int64 `json:"power_on_hours"`
		}
	} `json:"nvme_self_test_log"`
	Statistics struct {
		Pages []struct {
			Table []struct {
				Name  string
				Value int64
			}
		}
	} `json:"ata_device_statistics"`
	NVMe *struct {
		Warning   int    `json:"critical_warning"`
		Spare     int    `json:"available_spare"`
		SpareMin  int    `json:"available_spare_threshold"`
		Used      int    `json:"percentage_used"`
		Read      uint64 `json:"data_units_read"`
		Written   uint64 `json:"data_units_written"`
		Cycles    int64  `json:"power_cycles"`
		Unsafe    int64  `json:"unsafe_shutdowns"`
		MediaErrs int64  `json:"media_errors"`
		ErrorLog  int64  `json:"num_err_log_entries"`
		Warm      int64  `json:"warning_temp_time"`
		Hot       int64  `json:"critical_comp_time"`
	} `json:"nvme_smart_health_information_log"`
}

// Parse reads the output of Args for one drive. smartctl's exit status is no help: it is not zero
// for harmless reasons too, while the answer is complete.
func Parse(device, out string) (Disk, error) {
	var s smart
	if err := decode(out, &s); err != nil {
		return Disk{}, err
	}
	d := Disk{Device: device, Model: s.Model, Serial: s.Serial, Capacity: s.Capacity.Bytes, Level: Unknown, Problems: []string{},
		Firmware: s.Firmware, Interface: s.SATA.String, LinkSpeed: s.Speed.Max.String, LinkSpeedNow: s.Speed.Current.String,
		FormFactor: s.FormFactor.Name, PowerCycles: s.PowerCycles, Attributes: []Attribute{}, SelfTests: []SelfTest{}}
	if d.Model == "" {
		d.Model = s.Product
	}
	if d.Firmware == "" {
		d.Firmware = s.Revision
	}
	if s.NVMeVersion.String != "" {
		d.Interface = "NVMe " + s.NVMeVersion.String
	}
	if s.Rotation != nil && *s.Rotation > 0 {
		d.RPM = s.Rotation
	}
	if d.Capacity == 0 {
		d.Capacity = s.NVMeSize
	}
	for _, m := range s.Smartctl.Messages {
		if strings.Contains(m.String, "STANDBY") || strings.Contains(m.String, "SLEEP") {
			d.Standby = true
		}
	}
	switch {
	case s.NVMe != nil || s.Device.Protocol == "NVMe":
		d.Kind, d.TooHot = "nvme", 75
	case s.Rotation != nil && *s.Rotation == 0:
		d.Kind, d.TooHot = "ssd", 70
	case s.Rotation != nil:
		d.Kind, d.TooHot = "hdd", 55
	default:
		d.TooHot = 70
	}
	if s.Heat != nil && s.Heat.Current > 0 {
		d.Temperature = &s.Heat.Current
	}
	if s.PowerOn != nil {
		d.PowerOnHours = &s.PowerOn.Hours
	}
	for _, a := range s.ATA.Table {
		raw := a.Raw.Value
		switch a.ID {
		case 5:
			d.Reallocated = &raw
		case 197:
			d.Pending = &raw
		case 198:
			d.Lost = &raw
		case 199:
			d.CRCErrors = &raw
		}
		shown := a.Raw.String
		if shown == "" {
			shown = strconv.FormatInt(raw, 10)
		}
		d.Attributes = append(d.Attributes, Attribute{ID: a.ID, Name: a.Name, Value: a.Value, Worst: a.Worst, Threshold: a.Thresh,
			Raw: shown, Prefailure: a.Flags.Prefailure, Failed: a.WhenFailed})
	}
	for _, x := range s.ATATests.Standard.Table {
		d.SelfTests = append(d.SelfTests, SelfTest{Type: x.Type.String, Result: x.Status.String, Passed: x.Status.Passed != nil && *x.Status.Passed, Hours: x.Hours})
	}
	for _, x := range s.NVMeTests.Table {
		d.SelfTests = append(d.SelfTests, SelfTest{Type: x.Code.String, Result: x.Result.String, Passed: x.Result.Value == 0, Hours: x.Hours})
	}
	d.SelfTests = d.SelfTests[:min(len(d.SelfTests), MaxSelfTests)]
	for _, page := range s.Statistics.Pages {
		for _, v := range page.Table {
			switch v.Name {
			case "Logical Sectors Written":
				written := uint64(v.Value) * max(s.Block, 512)
				d.Written = &written
			case "Logical Sectors Read":
				read := uint64(v.Value) * max(s.Block, 512)
				d.Read = &read
			case "Percentage Used Endurance Indicator":
				wear := int(v.Value)
				d.Wear = &wear
			}
		}
	}
	if n := s.NVMe; n != nil {
		// The standard counts in thousands of 512-byte blocks.
		written, read := n.Written*512_000, n.Read*512_000
		d.Spare, d.Wear, d.Written, d.Read, d.MediaErrors = &n.Spare, &n.Used, &written, &read, &n.MediaErrs
		d.PowerCycles, d.UnsafeShutdowns, d.ErrorLog, d.WarmMinutes, d.HotMinutes = &n.Cycles, &n.Unsafe, &n.ErrorLog, &n.Warm, &n.Hot
	}
	d.judge(s)
	return d, nil
}

func (d *Disk) judge(s smart) {
	found := func(problem, level string, bad bool) {
		if !bad {
			return
		}
		d.Problems = append(d.Problems, problem)
		if level == Critical || d.Level != Critical {
			d.Level = level
		}
	}
	positive := func(n *int64) bool { return n != nil && *n > 0 }
	if s.Status != nil {
		d.Level = OK
	}
	found(ProblemFailing, Critical, s.Status != nil && !s.Status.Passed)
	found(ProblemPending, Warning, positive(d.Pending))
	found(ProblemUncorrectable, Warning, positive(d.Lost))
	found(ProblemMedia, Warning, positive(d.MediaErrors))
	found(ProblemSpare, Critical, s.NVMe != nil && s.NVMe.SpareMin > 0 && s.NVMe.Spare < s.NVMe.SpareMin)
	found(ProblemWear, Warning, d.Wear != nil && *d.Wear >= 100)
	found(ProblemHot, Warning, d.Temperature != nil && *d.Temperature >= d.TooHot)
	// Replaced sectors alone are history; the page mentions them without calling the drive bad.
	if positive(d.Reallocated) {
		d.Problems = append(d.Problems, ProblemReallocated)
	}
}
