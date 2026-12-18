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
	"owohost/internal/update"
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
func alertInputs(machines *inventory.Monitor, hosts *monitor.Monitor, record *journal.Journal, updater *update.Updater, drives *diskhealth.Monitor, protected []string, peers func() []alert.Peer) func(time.Time) alert.Inputs {
	return func(now time.Time) alert.Inputs {
		snap := machines.Snapshot()
		in := alert.Inputs{
			Now:             now,
			InventoryStatus: snap.Status,
			InventoryKnown:  !snap.Updated.IsZero(),
			PowerDone:       map[string]time.Time{},
		}
		for _, m := range snap.Machines {
			in.Machines = append(in.Machines, alert.Machine{ID: m.ID, Name: m.Name, Power: m.Power, Protected: slices.Contains(protected, m.Name) || slices.Contains(protected, m.File)})
		}
		if view, _ := hosts.View(); view.Storage != nil {
			for _, v := range view.Storage.Volumes {
				if v.Capacity != nil {
					in.Volumes = append(in.Volumes, alert.Volume{Path: v.Path, Percent: v.Capacity.Percent})
				}
			}
		}
		in.Drives = alertDrives(drives)
		for _, e := range record.Recent("", 500) {
			switch {
			case e.Kind == "power" && e.Result == "ok" && e.At.After(in.PowerDone[e.VMID]):
				in.PowerDone[e.VMID] = e.At
			case e.Kind == "login" && (e.Result == "wrongPassword" || e.Result == "locked"):
				in.LoginFailures = append(in.LoginFailures, alert.LoginFailure{At: e.At, Client: e.Client})
			}
		}
		if st := updater.Status(); st.Available && st.Latest != nil {
			in.UpdateTag = st.Latest.Tag
		}
		in.Peers = peers()
		return in
	}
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
