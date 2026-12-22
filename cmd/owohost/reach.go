package main

import (
	"context"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"owohost/internal/cloudflare"
	"owohost/internal/ddns"
	"owohost/internal/diskhealth"
	"owohost/internal/forward"
	"owohost/internal/groups"
	"owohost/internal/host"
	"owohost/internal/hostadmin"
	"owohost/internal/httpapi"
	"owohost/internal/journal"
	"owohost/internal/netcfg"
	"owohost/internal/vmstats"
)

// openForwards starts the port forwards.
func openForwards(dir string) (*forward.Manager, error) {
	opts := forward.Options{Dir: dir, Sockets: listeningSockets}
	m, err := forward.Open(opts)
	if err != nil && setAside(dir, "forwards.json", err) {
		return forward.Open(opts)
	}
	return m, err
}

func listeningSockets(protocol string) []forward.Socket {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var out []forward.Socket
	for _, s := range host.Sockets(ctx, protocol) {
		out = append(out, forward.Socket(s))
	}
	return out
}

func openDDNS(dir string, record *journal.Journal) (*ddns.Service, error) {
	opts := ddns.Options{Dir: dir, Provider: cloudflare.New(), PublicIP: ddns.PublicIP, Report: httpapi.DDNSReport(record)}
	s, err := ddns.Open(opts)
	if err != nil && setAside(dir, "ddns.json", err) {
		return ddns.Open(opts)
	}
	return s, err
}

// openGroups reads the folders machines are sorted into. They are a convenience, so damage does not
// keep the panel from starting.
func openGroups(dir string) (*groups.Store, error) {
	s, err := groups.Open(dir)
	if err != nil && setAside(dir, "groups.json", err) {
		return groups.Open(dir)
	}
	return s, err
}

// vmDiskIO asks the privileged helper for the disk counters of the VM processes.
func vmDiskIO(helper *hostadmin.Client) func(context.Context) (map[int]vmstats.Bytes, string) {
	return func(ctx context.Context) (map[int]vmstats.Bytes, string) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		var out map[int]vmstats.Bytes
		return out, helperCode(helper.Get(ctx, "/vmio", &out))
	}
}

func readDrives(helper *hostadmin.Client) func(context.Context) (diskhealth.Report, string) {
	return func(ctx context.Context) (diskhealth.Report, string) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		var out diskhealth.Report
		return out, helperCode(helper.Get(ctx, "/disks", &out))
	}
}

func helperCode(err error) string {
	if err == nil {
		return ""
	}
	if e := hostadmin.AsError(err); e != nil {
		return e.Code
	}
	return "failed"
}

// setAside keeps a damaged settings file for inspection, so the panel can start without it.
func setAside(dir, name string, reason error) bool {
	file := filepath.Join(dir, name)
	slog.Warn("settings are damaged and were set aside", "file", file+".damaged", "error", reason)
	return os.Rename(file, file+".damaged") == nil
}

// openOrSetAside opens settings the panel can do without, and starts over when their file is damaged.
func openOrSetAside[T any](dir, name string, open func() (T, error)) (T, error) {
	v, err := open()
	if err != nil && setAside(dir, name, err) {
		return open()
	}
	return v, err
}

// wireGuardEndpoints offers this host's addresses, and the router's public IPv4 address asked from
// the same services dynamic DNS uses, as the address WireGuard clients dial.
func wireGuardEndpoints() *httpapi.Endpoints {
	return &httpapi.Endpoints{
		Addresses: netcfg.HostAddresses,
		Router4:   func(ctx context.Context) (netip.Addr, error) { return ddns.PublicIP(ctx, false) },
		Route4:    netcfg.RouteSource4,
	}
}
