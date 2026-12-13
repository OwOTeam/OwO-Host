package main

import (
	"log/slog"
	"os"
	"slices"
	"time"

	"owovm/internal/alert"
	"owovm/internal/inventory"
	"owovm/internal/journal"
	"owovm/internal/monitor"
	"owovm/internal/update"
)

// alertChannels reads webhook addresses from OWOVM_ALERT_WEBHOOKS, never from a flag: robot
// addresses contain their key, and a command line is visible to every local user.
func alertChannels() []alert.Channel {
	channels, problems := alert.ParseChannels(os.Getenv("OWOVM_ALERT_WEBHOOKS"))
	for _, err := range problems {
		slog.Warn("alert webhook ignored", "reason", err)
	}
	return channels
}

// alertInputs gathers what the rules look at from the panel's own monitors.
func alertInputs(machines *inventory.Monitor, hosts *monitor.Monitor, record *journal.Journal, updater *update.Updater, protected []string) func(time.Time) alert.Inputs {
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
		return in
	}
}
