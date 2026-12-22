package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"os"

	"owohost/internal/alert"
	"owohost/internal/host"
	"owohost/internal/inventory"
	"owohost/internal/monitor"
	"owohost/internal/peer"
	"owohost/internal/update"
)

// certFingerprint is the SHA-256 of the first certificate in a PEM file, as other panels see it.
func certFingerprint(file string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return ""
	}
	sum := sha256.Sum256(block.Bytes)
	return hex.EncodeToString(sum[:])
}

// peerStatus is the read-only summary this panel gives its peers.
func peerStatus(name func() string, hosts *monitor.Monitor, machines *inventory.Monitor, alerts *alert.Manager, cockpit *host.Cockpit) func() peer.Status {
	return func() peer.Status {
		s := peer.Status{Name: name(), Version: update.Version, GPUs: []peer.GPU{}, VMs: []peer.VM{}, Alerts: []peer.Alert{}, Cockpit: cockpit.URL()}
		view, _ := hosts.View()
		if n := len(view.History); n > 0 {
			p := view.History[n-1]
			s.CPU = p.CPU
			if p.Memory != nil && p.Memory.Total > 0 {
				used := 100 * (1 - float64(p.Memory.Available)/float64(p.Memory.Total))
				s.Memory = &used
			}
			for _, g := range p.GPUs {
				s.GPUs = append(s.GPUs, peer.GPU{Name: g.Name, MemoryUsed: g.MemoryUsed, MemoryTotal: g.MemoryTotal})
			}
		}
		if view.Storage != nil {
			for _, v := range view.Storage.Volumes {
				if v.Capacity != nil {
					used := v.Capacity.Percent
					s.Disk, s.DiskPath = &used, v.Path
					break
				}
			}
		}
		for _, m := range machines.Snapshot().Machines {
			s.VMs = append(s.VMs, peer.VM{Name: m.Name, Power: m.Power})
		}
		for _, a := range alerts.View().Active {
			s.Alerts = append(s.Alerts, peer.Alert{Severity: string(a.Severity), Title: a.Title})
		}
		return s
	}
}

// peerAlerts gives the alert engine the paired panels; nil until the store exists.
func peerAlerts(store **peer.Store) func() []alert.Peer {
	return func() []alert.Peer {
		if *store == nil {
			return nil
		}
		ids, names, online, changed := (*store).States()
		out := make([]alert.Peer, len(ids))
		for i := range ids {
			out[i] = alert.Peer{ID: ids[i], Name: names[i], Online: online[i], Changed: changed[i]}
		}
		return out
	}
}
