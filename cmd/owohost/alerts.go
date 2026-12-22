package main

import (
	"log/slog"
	"slices"
	"time"

	"owohost/internal/alert"
	"owohost/internal/ctl"
	"owohost/internal/diskhealth"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/monitor"
	"owohost/internal/power"
	"owohost/internal/update"
	"owohost/internal/vmstats"
)

// alertChannels reads webhook addresses from OWOHOST_ALERT_WEBHOOKS, never from a flag: robot
// addresses contain their key, and a command line is visible to every local user.
func alertChannels() []alert.Channel {
	channels, problems := alert.ParseChannels(ctl.Setting("ALERT_WEBHOOKS"))
	for _, err := range problems {
		slog.Warn("alert webhook ignored", "reason", err)
	}
	return channels
}

// alertInputs gathers what the rules look at from the panel's own monitors.
func alertInputs(machines *inventory.Monitor, operations *power.Service, vmwareMissing func() bool, hosts *monitor.Monitor, usage *vmstats.Sampler, thresholds *alert.ThresholdStore, record *journal.Journal, updater *update.Updater, drives *diskhealth.Monitor, protected []string, peers func() []alert.Peer, dns func() *alert.DNS) func(time.Time) alert.Inputs {
	return func(now time.Time) alert.Inputs {
		snap := machines.Snapshot()
		in := alert.Inputs{
			Now:             now,
			InventoryStatus: snap.Status,
			InventoryKnown:  !snap.Updated.IsZero(),
			PowerDone:       map[string]time.Time{},
		}
		if snap.Status != "connected" && snap.Status != "partial" && vmwareMissing() {
			in.InventoryStatus, snap.Machines = "unconfigured", nil
		}
		if thresholds != nil {
			in.Thresholds = thresholds.Get()
		}
		names := make(map[string]string, len(snap.Machines))
		states := make(map[string]string, len(snap.Machines))
		for _, m := range snap.Machines {
			names[m.ID] = m.Name
			states[m.ID] = m.Power
			in.Machines = append(in.Machines, alert.Machine{ID: m.ID, Name: m.Name, Power: m.Power, Protected: slices.Contains(protected, m.Name) || slices.Contains(protected, m.File),
				Busy: operations != nil && operations.Busy(m.ID)})
		}
		view, _ := hosts.View()
		if view.Storage != nil {
			in.Volumes = []alert.Volume{}
			for _, v := range view.Storage.Volumes {
				volume := alert.Volume{Path: v.Path, Unread: v.Capacity == nil}
				if v.Capacity != nil {
					volume.Percent = v.Capacity.Percent
				}
				in.Volumes = append(in.Volumes, volume)
			}
		}
		if n := len(view.History); n > 0 {
			p := view.History[n-1]
			if p.CPU != nil {
				cpu := *p.CPU
				in.HostCPU = &cpu
			}
			if p.Memory != nil && p.Memory.Total > 0 {
				used := float64(p.Memory.Total-p.Memory.Available) / float64(p.Memory.Total) * 100
				in.HostMemory = &used
			}
			loopback := map[string]bool{}
			for _, link := range view.Interfaces {
				if link.Loopback {
					loopback[link.Name] = true
				}
			}
			var maxUp, maxDown *alert.NetReading
			for name, rate := range p.Rates {
				if loopback[name] {
					continue
				}
				if maxUp == nil || rate.Tx > maxUp.BytesPerS {
					maxUp = &alert.NetReading{Interface: name, BytesPerS: rate.Tx}
				}
				if maxDown == nil || rate.Rx > maxDown.BytesPerS {
					maxDown = &alert.NetReading{Interface: name, BytesPerS: rate.Rx}
				}
			}
			in.HostNetUp, in.HostNetDown = maxUp, maxDown
		}
		if usage != nil {
			for _, u := range usage.Latest() {
				r := alert.VMReading{ID: u.ID, Name: names[u.ID], Running: states[u.ID] == "poweredOn", PowerUnknown: states[u.ID] == "unknown"}
				if u.Space != nil {
					total := u.Space.Total
					r.DiskBytes = &total
				}
				if u.Point != nil {
					cpu := u.Point.CPU
					r.CPU = &cpu
					if u.MemoryLimit > 0 {
						mem := float64(u.Point.Memory) / float64(u.MemoryLimit) * 100
						r.MemoryPercent = &mem
					}
					if u.Point.Sent != nil {
						up := *u.Point.Sent
						r.NetUp = &up
					}
					if u.Point.Received != nil {
						down := *u.Point.Received
						r.NetDown = &down
					}
				}
				in.VMUsage = append(in.VMUsage, r)
			}
		}
		in.Drives = alertDrives(drives)
		for _, e := range record.Recent("", 500) {
			switch {
			case changedPower(e) && e.At.After(in.PowerDone[e.VMID]):
				in.PowerDone[e.VMID] = e.At
			case e.Kind == "login" && (e.Result == "wrongPassword" || e.Result == "locked"):
				in.LoginFailures = append(in.LoginFailures, alert.LoginFailure{At: e.At, Client: e.Client})
			}
		}
		if st := updater.Status(); st.Available && st.Latest != nil {
			in.UpdateTag = st.Latest.Tag
		}
		in.Peers = peers()
		in.DNS = dns()
		return in
	}
}

// changedPower tells whether a journal entry explains that a machine is not running any more. A guest
// may take longer to shut down than the panel waits ("offline"), and reverting to a snapshot taken
// while the machine was off turns it off, whatever vmrun reports in the end.
func changedPower(e journal.Entry) bool {
	switch e.Kind {
	case "power":
		return e.Result == "ok" || e.Result == "offline"
	case "vm":
		return e.Action == "revert" && (e.Result == "ok" || e.Result == "offline" || e.Result == "upstreamError")
	}
	return false
}

// driveTroubles words the problems worth a message. Replaced sectors alone are only shown on the
// page, and the temperature has a rule of its own.
var driveTroubles = map[string]string{
	diskhealth.ProblemFailing:       "Drive self-test predicts failure",
	diskhealth.ProblemPending:       "Unreadable sectors",
	diskhealth.ProblemUncorrectable: "Uncorrectable sectors",
	diskhealth.ProblemMedia:         "Data errors",
	diskhealth.ProblemSpare:         "Low on spare blocks",
	diskhealth.ProblemWear:          "Writes exceed the rated endurance",
}

// alertDrives is nil until the privileged helper has answered, so nothing is judged without a reading.
func alertDrives(m *diskhealth.Monitor) []alert.Drive {
	if m == nil {
		return nil
	}
	view := m.View()
	if view.At.IsZero() || !view.Installed {
		return nil
	}
	out := []alert.Drive{}
	for _, d := range view.Disks {
		drive := alert.Drive{Device: d.Device, Model: d.Model, Failing: d.Level == diskhealth.Critical, Temperature: d.Temperature, TooHot: d.TooHot}
		for _, p := range d.Problems {
			if text := driveTroubles[p]; text != "" {
				drive.Troubles = append(drive.Troubles, text)
			}
		}
		out = append(out, drive)
	}
	return out
}
